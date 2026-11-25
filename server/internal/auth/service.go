// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 The Syvoray File Master Authors

package auth

import (
	"context"
	"encoding/base64"
	"errors"
	"fmt"
	"strings"
	"sync"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"golang.org/x/text/language"

	"github.com/syvoray/sfm/server/internal/apperr"
	"github.com/syvoray/sfm/server/internal/store"
	"github.com/syvoray/sfm/server/internal/store/db"
)

// User is an account on the server.
type User struct {
	ID        uuid.UUID
	Email     string // trimmed and lowercased
	Name      string
	Role      Role
	Locale    string // BCP 47 in canonical form ("pt-BR")
	Disabled  bool
	CreatedAt time.Time
}

// Session is one signed-in device.
type Session struct {
	ID         uuid.UUID
	UserID     uuid.UUID
	DeviceName string
	Platform   string
	CreatedAt  time.Time
	LastUsedAt time.Time // the last rotation of the refresh token
	ExpiresAt  time.Time
}

// Device describes the client that signs in.
type Device struct {
	Name     string // 1 to 100 characters after trimming
	Platform string // android | ios | macos | windows | linux | cli | other
}

// NewUser is the input of CreateFirstAdmin and CreateUser.
type NewUser struct {
	Email    string
	Name     string
	Password string // 8 to 1024 characters
	Role     Role
	Locale   string // BCP 47; empty means "en"
}

// Issued is what a sign-in or a refresh gives the client.
type Issued struct {
	AccessToken     string
	AccessExpiresAt time.Time
	RefreshToken    string
	User            User
	Session         Session
}

// UserChanges is an admin's edit of a user; nil fields stay as they are.
type UserChanges struct {
	Name     *string
	Role     *Role
	Locale   *string
	Disabled *bool
	Password *string
}

// MeChanges is a user's edit of their own account; NewPassword needs CurrentPassword.
type MeChanges struct {
	Name            *string
	Locale          *string
	CurrentPassword *string
	NewPassword     *string
}

// maxPasswordBytes is the longest password, in bytes, that any account can have (1024
// characters of up to 4 bytes). A longer one is refused before it is hashed.
const maxPasswordBytes = 4 * 1024

// RefreshGrace is how long after a rotation the previous refresh token is still honoured.
const RefreshGrace = 60 * time.Second

// Page sizes of ListUsers.
const (
	defaultPageLimit = 50
	maxPageLimit     = 200
)

// Reasons stored in sessions.revoked_reason.
const (
	reasonLogout          = "logout"
	reasonRevoked         = "revoked"
	reasonRefreshReused   = "refresh_reused"
	reasonPasswordChanged = "password_changed"
	reasonPasswordReset   = "password_reset"
	reasonDisabled        = "disabled"
)

// Service manages users and their device sessions.
type Service struct {
	st         *store.Store
	tokens     *Tokens
	refreshTTL time.Duration
	hooks      []func(ctx context.Context, tx pgx.Tx, u User) error
}

// NewService builds the account service. Its clock is tokens.Now.
func NewService(st *store.Store, tokens *Tokens, refreshTTL time.Duration) *Service {
	return &Service{st: st, tokens: tokens, refreshTTL: refreshTTL}
}

// OnUserCreated registers a function called inside the transaction that creates a user.
// files.Service uses it to give every user a personal space (Task 8). Register hooks before
// serving requests: the list is not guarded.
func (s *Service) OnUserCreated(fn func(ctx context.Context, tx pgx.Tx, u User) error) {
	s.hooks = append(s.hooks, fn)
}

// now is the service clock at the precision PostgreSQL stores, so that values computed here
// equal the ones read back.
func (s *Service) now() time.Time { return s.tokens.Now().Truncate(time.Microsecond) }

// SetupNeeded reports true while no user exists.
func (s *Service) SetupNeeded(ctx context.Context) (bool, error) {
	n, err := s.st.Queries().CountUsers(ctx)
	if err != nil {
		return false, fmt.Errorf("auth: count users: %w", err)
	}
	return n == 0, nil
}

// CreateFirstAdmin creates an admin (whatever nu.Role says) and signs them in, only while the
// server has no user; apperr.Conflict "setup_done" otherwise.
func (s *Service) CreateFirstAdmin(ctx context.Context, nu NewUser, dev Device) (Issued, error) {
	nu.Role = RoleAdmin
	in, err := prepareUser(nu)
	if err != nil {
		return Issued{}, err
	}
	if dev, err = checkDevice(dev); err != nil {
		return Issued{}, err
	}
	var out Issued
	err = s.st.InTx(ctx, func(tx pgx.Tx, q *db.Queries) error {
		if err := q.LockAccounts(ctx); err != nil {
			return fmt.Errorf("auth: lock accounts: %w", err)
		}
		n, err := q.CountUsers(ctx)
		if err != nil {
			return fmt.Errorf("auth: count users: %w", err)
		}
		if n > 0 {
			return apperr.New(apperr.Conflict, "setup_done", "the server already has an administrator")
		}
		u, err := s.insertUser(ctx, tx, q, in)
		if err != nil {
			return err
		}
		out, err = s.signIn(ctx, q, u, dev)
		return err
	})
	if err != nil {
		return Issued{}, err
	}
	return out, nil
}

// dummyHash is verified when an email is unknown, so that the answer takes as long as a real check.
var dummyHash = sync.OnceValue(func() string {
	h, err := HashPassword("sfm: no account has this password")
	if err != nil {
		panic("auth: dummy hash: " + err.Error())
	}
	return h
})

// Login checks an email and password and opens a session for dev.
func (s *Service) Login(ctx context.Context, email, password string, dev Device) (Issued, error) {
	dev, err := checkDevice(dev)
	if err != nil {
		return Issued{}, err
	}
	invalid := apperr.New(apperr.Unauthenticated, "invalid_credentials", "the email or the password is wrong")
	if len(password) > maxPasswordBytes {
		return Issued{}, invalid // no account has it: hashing it would be free work for an attacker
	}
	q := s.st.Queries()
	u, err := q.GetUserByEmail(ctx, strings.ToLower(strings.TrimSpace(email)))
	if errors.Is(err, pgx.ErrNoRows) {
		// The same work, and under load the same 503, as for a known email.
		if _, err := VerifyPassword(dummyHash(), password); err != nil {
			return Issued{}, err
		}
		return Issued{}, invalid
	}
	if err != nil {
		return Issued{}, fmt.Errorf("auth: find user: %w", err)
	}
	ok, err := VerifyPassword(u.PasswordHash, password)
	if err != nil {
		return Issued{}, fmt.Errorf("auth: stored hash of user %s: %w", u.ID, err)
	}
	if !ok {
		return Issued{}, invalid
	}
	if u.DisabledAt != nil {
		return Issued{}, apperr.New(apperr.Unauthenticated, "account_disabled", "this account is disabled")
	}
	return s.signIn(ctx, q, u, dev)
}

// Refresh exchanges a refresh token for a new access token, rotating the refresh token.
func (s *Service) Refresh(ctx context.Context, refreshToken string) (Issued, error) {
	sid, gen, err := s.tokens.ParseRefresh(refreshToken)
	if err != nil {
		return Issued{}, apperr.Wrap(apperr.Unauthenticated, "invalid_refresh_token", "the refresh token is not valid", err)
	}
	now := s.now()
	var out Issued
	reused := false
	err = s.st.InTx(ctx, func(_ pgx.Tx, q *db.Queries) error {
		sess, err := q.GetSessionForUpdate(ctx, sid)
		if errors.Is(err, pgx.ErrNoRows) {
			return sessionEnded()
		}
		if err != nil {
			return fmt.Errorf("auth: lock session: %w", err)
		}
		if sess.RevokedAt != nil || !sess.ExpiresAt.After(now) {
			return sessionEnded()
		}
		u, err := q.GetUser(ctx, sess.UserID)
		if err != nil {
			return fmt.Errorf("auth: session user: %w", err)
		}
		if u.DisabledAt != nil {
			return sessionEnded()
		}
		switch {
		case gen == sess.RefreshGeneration:
			expires := now.Add(s.refreshTTL)
			if err := q.RotateSession(ctx, db.RotateSessionParams{ID: sid, Now: now, ExpiresAt: expires}); err != nil {
				return fmt.Errorf("auth: rotate session: %w", err)
			}
			sess.RefreshGeneration++
			sess.RotatedAt, sess.ExpiresAt, sess.UpdatedAt = now, expires, now
		case gen == sess.RefreshGeneration-1 && now.Sub(sess.RotatedAt) <= RefreshGrace:
			// Two clients of one device refreshed at once: the late one gets the current token.
		default:
			// A token two or more generations old was stolen or replayed: end the session.
			if _, err := q.RevokeSession(ctx, db.RevokeSessionParams{
				ID: sid, UserID: sess.UserID, Reason: ptr(reasonRefreshReused),
			}); err != nil {
				return fmt.Errorf("auth: revoke session: %w", err)
			}
			reused = true
			return nil // commit the revocation
		}
		out = s.issue(u, sess)
		return nil
	})
	if err != nil {
		return Issued{}, err
	}
	if reused {
		return Issued{}, apperr.New(apperr.Unauthenticated, "refresh_reused", "this refresh token was already used: sign in again")
	}
	return out, nil
}

// Authenticate checks an access token and its session, and returns the user's current role.
// A database failure comes back as it is, not as an *apperr.Error.
func (s *Service) Authenticate(ctx context.Context, accessToken string) (Principal, error) {
	claims, err := s.tokens.ParseAccess(accessToken)
	if err != nil {
		return Principal{}, apperr.Wrap(apperr.Unauthenticated, "invalid_token", "the access token is invalid or has expired", err)
	}
	row, err := s.st.Queries().GetSessionPrincipal(ctx, db.GetSessionPrincipalParams{ID: claims.SessionID, Now: s.now()})
	if errors.Is(err, pgx.ErrNoRows) {
		return Principal{}, sessionEnded()
	}
	if err != nil {
		return Principal{}, fmt.Errorf("auth: session of an access token: %w", err)
	}
	if row.UserID != claims.UserID {
		return Principal{}, sessionEnded()
	}
	return Principal{UserID: row.UserID, SessionID: row.SessionID, Role: Role(row.Role)}, nil
}

// SessionActive reports whether the session is live: not revoked, not expired, its user enabled.
func (s *Service) SessionActive(ctx context.Context, sessionID uuid.UUID) (bool, error) {
	_, err := s.st.Queries().GetSessionPrincipal(ctx, db.GetSessionPrincipalParams{ID: sessionID, Now: s.now()})
	if errors.Is(err, pgx.ErrNoRows) {
		return false, nil
	}
	if err != nil {
		return false, fmt.Errorf("auth: session state: %w", err)
	}
	return true, nil
}

// Logout ends the principal's session. Ending an ended session is not an error.
func (s *Service) Logout(ctx context.Context, p Principal) error {
	if _, err := s.st.Queries().RevokeSession(ctx, db.RevokeSessionParams{
		ID: p.SessionID, UserID: p.UserID, Reason: ptr(reasonLogout),
	}); err != nil {
		return fmt.Errorf("auth: logout: %w", err)
	}
	return nil
}

// User returns a user by id: apperr.NotFound "user_not_found" when there is none.
func (s *Service) User(ctx context.Context, id uuid.UUID) (User, error) {
	u, err := s.st.Queries().GetUser(ctx, id)
	if errors.Is(err, pgx.ErrNoRows) {
		return User{}, userNotFound()
	}
	if err != nil {
		return User{}, fmt.Errorf("auth: get user: %w", err)
	}
	return userFrom(u), nil
}

// Session returns a session by id: apperr.NotFound "session_not_found" when there is none.
func (s *Service) Session(ctx context.Context, id uuid.UUID) (Session, error) {
	sess, err := s.st.Queries().GetSession(ctx, id)
	if errors.Is(err, pgx.ErrNoRows) {
		return Session{}, sessionNotFound()
	}
	if err != nil {
		return Session{}, fmt.Errorf("auth: get session: %w", err)
	}
	return sessionFrom(sess), nil
}

// UpdateMe changes the principal's own account. A new password ends every other session.
func (s *Service) UpdateMe(ctx context.Context, p Principal, ch MeChanges) (User, error) {
	params := db.UpdateUserParams{ID: p.UserID}
	if ch.Name != nil {
		name, err := checkName(*ch.Name)
		if err != nil {
			return User{}, err
		}
		params.Name = &name
	}
	if ch.Locale != nil {
		locale, err := checkLocale(*ch.Locale)
		if err != nil {
			return User{}, err
		}
		params.Locale = &locale
	}
	if ch.NewPassword != nil {
		if ch.CurrentPassword == nil {
			return User{}, apperr.New(apperr.Invalid, "current_password_required", "changing the password needs the current password")
		}
		if err := checkPassword(*ch.NewPassword); err != nil {
			return User{}, err
		}
	}
	var out User
	err := s.st.InTx(ctx, func(_ pgx.Tx, q *db.Queries) error {
		u, err := q.GetUserForUpdate(ctx, p.UserID)
		if errors.Is(err, pgx.ErrNoRows) {
			return userNotFound()
		}
		if err != nil {
			return fmt.Errorf("auth: lock user: %w", err)
		}
		if ch.NewPassword != nil {
			ok := false
			if len(*ch.CurrentPassword) <= maxPasswordBytes {
				if ok, err = VerifyPassword(u.PasswordHash, *ch.CurrentPassword); err != nil {
					return fmt.Errorf("auth: stored hash of user %s: %w", u.ID, err)
				}
			}
			if !ok {
				// Invalid, not Unauthenticated: a 401 would make the app sign out.
				return apperr.New(apperr.Invalid, "wrong_password", "the current password is wrong")
			}
			hash, err := HashPassword(*ch.NewPassword)
			if err != nil {
				return err
			}
			params.PasswordHash = &hash
		}
		if u, err = q.UpdateUser(ctx, params); err != nil {
			return fmt.Errorf("auth: update user: %w", err)
		}
		if ch.NewPassword != nil {
			if _, err := q.RevokeUserSessions(ctx, db.RevokeUserSessionsParams{
				UserID: p.UserID, ExceptID: p.SessionID, Reason: ptr(reasonPasswordChanged),
			}); err != nil {
				return fmt.Errorf("auth: end other sessions: %w", err)
			}
		}
		out = userFrom(u)
		return nil
	})
	if err != nil {
		return User{}, err
	}
	return out, nil
}

// Sessions lists the principal's live sessions, most recently rotated first.
func (s *Service) Sessions(ctx context.Context, p Principal) ([]Session, error) {
	rows, err := s.st.Queries().ListSessions(ctx, db.ListSessionsParams{UserID: p.UserID, Now: s.now()})
	if err != nil {
		return nil, fmt.Errorf("auth: list sessions: %w", err)
	}
	out := make([]Session, 0, len(rows))
	for _, r := range rows {
		out = append(out, sessionFrom(r))
	}
	return out, nil
}

// RevokeSession ends one of the principal's sessions: apperr.NotFound "session_not_found" when
// the session is not theirs or has already ended.
func (s *Service) RevokeSession(ctx context.Context, p Principal, id uuid.UUID) error {
	n, err := s.st.Queries().RevokeSession(ctx, db.RevokeSessionParams{ID: id, UserID: p.UserID, Reason: ptr(reasonRevoked)})
	if err != nil {
		return fmt.Errorf("auth: revoke session: %w", err)
	}
	if n == 0 {
		return sessionNotFound()
	}
	return nil
}

// ListUsers pages through all users, oldest first; next is "" on the last page.
func (s *Service) ListUsers(ctx context.Context, cursor string, limit int) (users []User, next string, err error) {
	if limit == 0 {
		limit = defaultPageLimit
	}
	if limit < 1 || limit > maxPageLimit {
		return nil, "", apperr.New(apperr.Invalid, "invalid_limit", "limit must be between 1 and 200")
	}
	after := uuid.Nil
	if cursor != "" {
		raw, err := base64.RawURLEncoding.DecodeString(cursor)
		if err != nil || len(raw) != len(after) {
			return nil, "", apperr.New(apperr.Invalid, "invalid_cursor", "the cursor is not valid")
		}
		after = uuid.UUID(raw)
	}
	rows, err := s.st.Queries().ListUsers(ctx, db.ListUsersParams{AfterID: after, PageLimit: int32(limit + 1)})
	if err != nil {
		return nil, "", fmt.Errorf("auth: list users: %w", err)
	}
	if len(rows) > limit {
		rows = rows[:limit]
		last := rows[len(rows)-1].ID
		next = base64.RawURLEncoding.EncodeToString(last[:])
	}
	users = make([]User, 0, len(rows))
	for _, r := range rows {
		users = append(users, userFrom(r))
	}
	return users, next, nil
}

// CreateUser creates a user (an admin action; the caller checks the role).
func (s *Service) CreateUser(ctx context.Context, nu NewUser) (User, error) {
	in, err := prepareUser(nu)
	if err != nil {
		return User{}, err
	}
	var out User
	err = s.st.InTx(ctx, func(tx pgx.Tx, q *db.Queries) error {
		u, err := s.insertUser(ctx, tx, q, in)
		out = userFrom(u)
		return err
	})
	if err != nil {
		return User{}, err
	}
	return out, nil
}

// UpdateUser is an admin's edit of a user. The last active admin can be neither demoted nor
// disabled; disabling a user or resetting their password ends all their sessions.
func (s *Service) UpdateUser(ctx context.Context, actor Principal, id uuid.UUID, ch UserChanges) (User, error) {
	params := db.UpdateUserParams{ID: id, Disabled: ch.Disabled}
	if ch.Name != nil {
		name, err := checkName(*ch.Name)
		if err != nil {
			return User{}, err
		}
		params.Name = &name
	}
	if ch.Role != nil {
		if err := checkRole(*ch.Role); err != nil {
			return User{}, err
		}
		params.Role = ptr(string(*ch.Role))
	}
	if ch.Locale != nil {
		locale, err := checkLocale(*ch.Locale)
		if err != nil {
			return User{}, err
		}
		params.Locale = &locale
	}
	if ch.Password != nil {
		if err := checkPassword(*ch.Password); err != nil {
			return User{}, err
		}
		hash, err := HashPassword(*ch.Password)
		if err != nil {
			return User{}, err
		}
		params.PasswordHash = &hash
	}
	disables := ch.Disabled != nil && *ch.Disabled
	removesAdmin := disables || (ch.Role != nil && *ch.Role != RoleAdmin)
	var out User
	err := s.st.InTx(ctx, func(_ pgx.Tx, q *db.Queries) error {
		if removesAdmin {
			// Serialises with every other change that could leave the server without an admin.
			if err := q.LockAccounts(ctx); err != nil {
				return fmt.Errorf("auth: lock accounts: %w", err)
			}
		}
		u, err := q.GetUserForUpdate(ctx, id)
		if errors.Is(err, pgx.ErrNoRows) {
			return userNotFound()
		}
		if err != nil {
			return fmt.Errorf("auth: lock user: %w", err)
		}
		if removesAdmin && Role(u.Role) == RoleAdmin && u.DisabledAt == nil {
			n, err := q.CountActiveAdmins(ctx)
			if err != nil {
				return fmt.Errorf("auth: count admins: %w", err)
			}
			if n <= 1 {
				return apperr.New(apperr.Conflict, "last_admin", "the server needs at least one active administrator")
			}
		}
		if u, err = q.UpdateUser(ctx, params); err != nil {
			return fmt.Errorf("auth: update user: %w", err)
		}
		if disables || ch.Password != nil {
			reason := reasonPasswordReset
			if disables {
				reason = reasonDisabled
			}
			if _, err := q.RevokeUserSessions(ctx, db.RevokeUserSessionsParams{
				UserID: id, ExceptID: uuid.Nil, Reason: &reason,
			}); err != nil {
				return fmt.Errorf("auth: end sessions: %w", err)
			}
		}
		out = userFrom(u)
		return nil
	})
	if err != nil {
		return User{}, err
	}
	return out, nil
}

// preparedUser is a validated NewUser with its password hashed.
type preparedUser struct {
	email, name, hash, locale string
	role                      Role
}

func prepareUser(nu NewUser) (preparedUser, error) {
	email, err := checkEmail(nu.Email)
	if err != nil {
		return preparedUser{}, err
	}
	name, err := checkName(nu.Name)
	if err != nil {
		return preparedUser{}, err
	}
	if err := checkPassword(nu.Password); err != nil {
		return preparedUser{}, err
	}
	if err := checkRole(nu.Role); err != nil {
		return preparedUser{}, err
	}
	locale, err := checkLocale(nu.Locale)
	if err != nil {
		return preparedUser{}, err
	}
	hash, err := HashPassword(nu.Password)
	if err != nil {
		return preparedUser{}, err
	}
	return preparedUser{email: email, name: name, hash: hash, locale: locale, role: nu.Role}, nil
}

// insertUser inserts the user and runs the OnUserCreated hooks in the same transaction.
func (s *Service) insertUser(ctx context.Context, tx pgx.Tx, q *db.Queries, in preparedUser) (db.User, error) {
	id, err := uuid.NewV7()
	if err != nil {
		return db.User{}, fmt.Errorf("auth: user id: %w", err)
	}
	u, err := q.CreateUser(ctx, db.CreateUserParams{
		ID: id, Email: in.email, Name: in.name, PasswordHash: in.hash, Role: string(in.role), Locale: in.locale,
	})
	if err != nil {
		var pgErr *pgconn.PgError
		if errors.As(err, &pgErr) && pgErr.Code == "23505" && pgErr.ConstraintName == "users_email_key" {
			return db.User{}, apperr.Wrap(apperr.Conflict, "email_taken", "another account already uses this email", err)
		}
		return db.User{}, fmt.Errorf("auth: create user: %w", err)
	}
	for _, hook := range s.hooks {
		if err := hook(ctx, tx, userFrom(u)); err != nil {
			return db.User{}, fmt.Errorf("auth: after creating user %s: %w", u.ID, err)
		}
	}
	return u, nil
}

// signIn opens a session of generation 1 for u on dev.
func (s *Service) signIn(ctx context.Context, q *db.Queries, u db.User, dev Device) (Issued, error) {
	id, err := uuid.NewV7()
	if err != nil {
		return Issued{}, fmt.Errorf("auth: session id: %w", err)
	}
	now := s.now()
	sess, err := q.CreateSession(ctx, db.CreateSessionParams{
		ID: id, UserID: u.ID, DeviceName: dev.Name, Platform: dev.Platform, Now: now, ExpiresAt: now.Add(s.refreshTTL),
	})
	if err != nil {
		return Issued{}, fmt.Errorf("auth: create session: %w", err)
	}
	return s.issue(u, sess), nil
}

func (s *Service) issue(u db.User, sess db.Session) Issued {
	access, expires := s.tokens.Access(u.ID, sess.ID)
	return Issued{
		AccessToken:     access,
		AccessExpiresAt: expires,
		RefreshToken:    s.tokens.Refresh(sess.ID, sess.RefreshGeneration),
		User:            userFrom(u),
		Session:         sessionFrom(sess),
	}
}

func userFrom(u db.User) User {
	return User{
		ID: u.ID, Email: u.Email, Name: u.Name, Role: Role(u.Role), Locale: u.Locale,
		Disabled: u.DisabledAt != nil, CreatedAt: u.CreatedAt,
	}
}

func sessionFrom(s db.Session) Session {
	return Session{
		ID: s.ID, UserID: s.UserID, DeviceName: s.DeviceName, Platform: s.Platform,
		CreatedAt: s.CreatedAt, LastUsedAt: s.RotatedAt, ExpiresAt: s.ExpiresAt,
	}
}

func checkEmail(v string) (string, error) {
	e := strings.ToLower(strings.TrimSpace(v))
	local, domain, _ := strings.Cut(e, "@")
	if strings.Count(e, "@") != 1 || local == "" || domain == "" || len(e) > 254 ||
		strings.ContainsFunc(e, func(r rune) bool { return unicode.IsSpace(r) || unicode.IsControl(r) }) {
		return "", apperr.New(apperr.Invalid, "invalid_email", "the email address is not valid")
	}
	return e, nil
}

func checkName(v string) (string, error) {
	n := strings.TrimSpace(v)
	if c := utf8.RuneCountInString(n); c < 1 || c > 200 {
		return "", apperr.New(apperr.Invalid, "invalid_name", "the name must have 1 to 200 characters")
	}
	return n, nil
}

func checkPassword(v string) error {
	if c := utf8.RuneCountInString(v); c < 8 || c > 1024 {
		return apperr.New(apperr.Invalid, "invalid_password", "the password must have 8 to 1024 characters")
	}
	return nil
}

func checkRole(r Role) error {
	if r != RoleAdmin && r != RoleUser {
		return apperr.New(apperr.Invalid, "invalid_role", "the role must be admin or user")
	}
	return nil
}

func checkLocale(v string) (string, error) {
	v = strings.TrimSpace(v)
	if v == "" {
		return "en", nil
	}
	tag, err := language.Parse(v)
	if err != nil {
		return "", apperr.Wrap(apperr.Invalid, "invalid_locale", "the locale must be a BCP 47 language tag such as pt-BR", err)
	}
	return tag.String(), nil
}

var platforms = map[string]bool{
	"android": true, "ios": true, "macos": true, "windows": true, "linux": true, "cli": true, "other": true,
}

func checkDevice(d Device) (Device, error) {
	name := strings.TrimSpace(d.Name)
	if c := utf8.RuneCountInString(name); c < 1 || c > 100 {
		return Device{}, apperr.New(apperr.Invalid, "invalid_device_name", "the device name must have 1 to 100 characters")
	}
	if !platforms[d.Platform] {
		return Device{}, apperr.New(apperr.Invalid, "invalid_platform", "the platform must be one of android, ios, macos, windows, linux, cli, other")
	}
	return Device{Name: name, Platform: d.Platform}, nil
}

func sessionEnded() error {
	return apperr.New(apperr.Unauthenticated, "session_ended", "the session has ended: sign in again")
}

func userNotFound() error { return apperr.New(apperr.NotFound, "user_not_found", "no such user") }

func sessionNotFound() error {
	return apperr.New(apperr.NotFound, "session_not_found", "no such session")
}

func ptr[T any](v T) *T { return &v }
