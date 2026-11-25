// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 The Syvoray File Master Authors

package files

import (
	"context"
	"errors"
	"fmt"
	"io"
	"mime"
	"net/http"
	"path"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/syvoray/sfm/server/internal/apperr"
	"github.com/syvoray/sfm/server/internal/auth"
	"github.com/syvoray/sfm/server/internal/changes"
	"github.com/syvoray/sfm/server/internal/store/db"
)

// What PutFile does when the folder already has an item with the same name.
const (
	OnConflictVersion = "version" // a new version of the file with that name (the default)
	OnConflictRename  = "rename"  // a new file named "name (2).ext", "name (3).ext"…
	OnConflictFail    = "fail"    // name_conflict
)

// maxRenameAttempts bounds the search for a free "name (n)".
const maxRenameAttempts = 10000

// PutFileParams describes content to file under a folder.
type PutFileParams struct {
	ParentID    uuid.UUID
	Name        string
	BlobSHA256  string // content already in the blob store
	Size        int64
	MIME        string // "" lets the service sniff it
	ClientMTime *time.Time
	CreatedBy   uuid.UUID
	OnConflict  string // "version" | "rename" | "fail"; "" means "version"
	Device      string // name of the sending device; may be empty
}

// VersionView is a version as the API shows it.
type VersionView struct {
	Version
	Device    string
	CreatedBy uuid.UUID
	Current   bool
}

// OnVersionCreated registers a function called inside the transaction that makes a version current
// (upload, import, copy, restoring an old version). P02 part B uses it to start the pipeline.
// Register hooks before serving requests: the list is not guarded.
func (s *Service) OnVersionCreated(fn func(ctx context.Context, tx pgx.Tx, n Node, v Version) error) {
	s.versionHooks = append(s.versionHooks, fn)
}

// PutFile creates a file, or a new version of the sibling with the same name, according to OnConflict.
func (s *Service) PutFile(ctx context.Context, p PutFileParams) (Node, Version, error) {
	var n Node
	var v Version
	err := s.st.InTx(ctx, func(tx pgx.Tx, _ *db.Queries) error {
		var err error
		n, v, err = s.PutFileTx(ctx, tx, p)
		return err
	})
	if err != nil {
		return Node{}, Version{}, err
	}
	return n, v, nil
}

// PutFileTx is PutFile inside the caller's transaction (the upload marks itself finished in the same one).
func (s *Service) PutFileTx(ctx context.Context, tx pgx.Tx, p PutFileParams) (Node, Version, error) {
	policy := p.OnConflict
	if policy == "" {
		policy = OnConflictVersion
	}
	if policy != OnConflictVersion && policy != OnConflictRename && policy != OnConflictFail {
		return Node{}, Version{}, apperr.New(apperr.Invalid, "invalid_on_conflict", "on_conflict must be version, rename or fail")
	}
	name, err := CleanName(p.Name)
	if err != nil {
		return Node{}, Version{}, err
	}
	q := db.New(tx)
	parent, err := q.GetNode(ctx, p.ParentID)
	if errors.Is(err, pgx.ErrNoRows) {
		return Node{}, Version{}, nodeNotFound()
	}
	if err != nil {
		return Node{}, Version{}, fmt.Errorf("files: get parent: %w", err)
	}
	if err := lockSpace(ctx, q, parent.SpaceID); err != nil {
		return Node{}, Version{}, err
	}
	if err := liveFolder(ctx, q, p.ParentID); err != nil {
		return Node{}, Version{}, err
	}
	if err := s.ClaimBlob(ctx, tx, p.BlobSHA256, p.Size); err != nil {
		return Node{}, Version{}, err
	}
	mimeType, err := s.detectMIME(ctx, p.MIME, name, p.BlobSHA256)
	if err != nil {
		return Node{}, Version{}, err
	}
	in := newVersion{sha: p.BlobSHA256, size: p.Size, mime: mimeType, mtime: p.ClientMTime, device: p.Device, createdBy: p.CreatedBy}

	sibling, err := q.GetLiveChild(ctx, db.GetLiveChildParams{ParentID: &p.ParentID, NormalizedName: NameKey(name)})
	switch {
	case errors.Is(err, pgx.ErrNoRows):
		return s.createFile(ctx, tx, q, parent.SpaceID, p.ParentID, name, in)
	case err != nil:
		return Node{}, Version{}, fmt.Errorf("files: find sibling: %w", err)
	case policy == OnConflictVersion && NodeKind(sibling.Kind) == KindFile:
		return s.addVersion(ctx, tx, q, nodeFrom(sibling), in)
	case policy == OnConflictRename:
		free, err := freeName(ctx, q, p.ParentID, name)
		if err != nil {
			return Node{}, Version{}, err
		}
		return s.createFile(ctx, tx, q, parent.SpaceID, p.ParentID, free, in)
	default: // fail, or a folder has the name: a folder never gets versions
		return Node{}, Version{}, nameConflict(nil)
	}
}

// newVersion is the content of a version about to be inserted.
type newVersion struct {
	sha       string
	size      int64
	mime      string
	mtime     *time.Time
	device    string
	createdBy uuid.UUID
}

// createFile inserts a file node with version 1, runs the hooks and logs node_created.
func (s *Service) createFile(ctx context.Context, tx pgx.Tx, q *db.Queries, spaceID, parentID uuid.UUID, name string, in newVersion) (Node, Version, error) {
	nodeID, err := uuid.NewV7()
	if err != nil {
		return Node{}, Version{}, fmt.Errorf("files: node id: %w", err)
	}
	versionID, err := uuid.NewV7()
	if err != nil {
		return Node{}, Version{}, fmt.Errorf("files: version id: %w", err)
	}
	// The foreign key to the version is deferred: the node may point at it before it exists.
	if err := q.InsertNode(ctx, db.InsertNodeParams{
		ID: nodeID, SpaceID: spaceID, ParentID: &parentID, Kind: string(KindFile), Name: name,
		NormalizedName: NameKey(name), CurrentVersionID: &versionID, CreatedBy: in.createdBy,
	}); err != nil {
		if siblingNameTaken(err) {
			return Node{}, Version{}, nameConflict(err)
		}
		return Node{}, Version{}, fmt.Errorf("files: insert file: %w", err)
	}
	n, v, err := s.insertVersion(ctx, tx, q, nodeID, versionID, 1, in, false)
	if err != nil {
		return Node{}, Version{}, err
	}
	if _, err := changes.Append(ctx, tx, spaceID, nodeID, changes.NodeCreated); err != nil {
		return Node{}, Version{}, err
	}
	return n, v, nil
}

// addVersion makes in the next, current version of the file n and logs node_updated.
func (s *Service) addVersion(ctx context.Context, tx pgx.Tx, q *db.Queries, n Node, in newVersion) (Node, Version, error) {
	no, err := q.NextVersionNo(ctx, n.ID)
	if err != nil {
		return Node{}, Version{}, fmt.Errorf("files: next version number: %w", err)
	}
	versionID, err := uuid.NewV7()
	if err != nil {
		return Node{}, Version{}, fmt.Errorf("files: version id: %w", err)
	}
	nv, v, err := s.insertVersion(ctx, tx, q, n.ID, versionID, no, in, true)
	if err != nil {
		return Node{}, Version{}, err
	}
	if _, err := changes.Append(ctx, tx, n.SpaceID, n.ID, changes.NodeUpdated); err != nil {
		return Node{}, Version{}, err
	}
	return nv, v, nil
}

// insertVersion inserts the version (making it current when setCurrent; a new node already
// points at it) and runs the OnVersionCreated hooks in order. The caller appends to the change
// log, last in its transaction.
func (s *Service) insertVersion(ctx context.Context, tx pgx.Tx, q *db.Queries, nodeID, versionID uuid.UUID, no int32, in newVersion, setCurrent bool) (Node, Version, error) {
	if err := q.InsertVersion(ctx, db.InsertVersionParams{
		ID: versionID, NodeID: nodeID, VersionNo: no, BlobSha256: in.sha, Size: in.size, Mime: in.mime,
		ClientMtime: in.mtime, Device: in.device, CreatedBy: in.createdBy,
	}); err != nil {
		return Node{}, Version{}, fmt.Errorf("files: insert version: %w", err)
	}
	if setCurrent {
		if err := q.SetCurrentVersion(ctx, db.SetCurrentVersionParams{ID: nodeID, CurrentVersionID: &versionID}); err != nil {
			return Node{}, Version{}, fmt.Errorf("files: set current version: %w", err)
		}
	}
	row, err := q.GetNode(ctx, nodeID)
	if err != nil {
		return Node{}, Version{}, fmt.Errorf("files: read node: %w", err)
	}
	vrow, err := q.GetVersion(ctx, versionID)
	if err != nil {
		return Node{}, Version{}, fmt.Errorf("files: read version: %w", err)
	}
	n, v := nodeFrom(row), versionFrom(vrow)
	for _, hook := range s.versionHooks {
		if err := hook(ctx, tx, n, v); err != nil {
			return Node{}, Version{}, fmt.Errorf("files: after creating version %s: %w", v.ID, err)
		}
	}
	return n, v, nil
}

// detectMIME returns the given type, else the type of the extension, else the type sniffed
// from the first 512 bytes of the content.
func (s *Service) detectMIME(ctx context.Context, given, name, sha string) (string, error) {
	if given != "" {
		return given, nil
	}
	if t := mime.TypeByExtension(strings.ToLower(path.Ext(name))); t != "" {
		return t, nil
	}
	rc, err := s.blobs.Open(ctx, sha)
	if err != nil {
		return "", fmt.Errorf("files: open blob to sniff its type: %w", err)
	}
	defer func() { _ = rc.Close() }()
	head := make([]byte, 512)
	n, err := io.ReadFull(rc, head)
	if err != nil && !errors.Is(err, io.ErrUnexpectedEOF) && !errors.Is(err, io.EOF) {
		return "", fmt.Errorf("files: read blob to sniff its type: %w", err)
	}
	return http.DetectContentType(head[:n]), nil
}

// freeName returns the first of "base (2).ext", "base (3).ext"… that no live sibling uses.
// The caller holds the space lock, so the name stays free until it commits.
func freeName(ctx context.Context, q *db.Queries, parentID uuid.UUID, name string) (string, error) {
	for n := 2; n < maxRenameAttempts; n++ {
		candidate := numberedName(name, n)
		_, err := q.GetLiveChild(ctx, db.GetLiveChildParams{ParentID: &parentID, NormalizedName: NameKey(candidate)})
		if errors.Is(err, pgx.ErrNoRows) {
			return candidate, nil
		}
		if err != nil {
			return "", fmt.Errorf("files: find free name: %w", err)
		}
	}
	return "", nameConflict(nil)
}

// numberedName is name with " (n)" before its extension. The extension is what follows the last
// dot, unless that dot is the first character; a name without one gets " (n)" at the end. The
// base is shortened, at a character boundary, so the result fits in 255 bytes.
func numberedName(name string, n int) string {
	suffix := " (" + strconv.Itoa(n) + ")"
	base, ext := name, ""
	// An extension that leaves no room for a base and the suffix is treated as part of the name.
	if i := strings.LastIndexByte(name, '.'); i > 0 && len(name)-i+len(suffix) < maxNameBytes {
		base, ext = name[:i], name[i:]
	}
	for len(base)+len(suffix)+len(ext) > maxNameBytes && base != "" {
		_, size := utf8.DecodeLastRuneInString(base)
		base = base[:len(base)-size]
	}
	return base + suffix + ext
}

// Version returns a version by id.
func (s *Service) Version(ctx context.Context, versionID uuid.UUID) (Version, error) {
	v, err := s.st.Queries().GetVersion(ctx, versionID)
	if errors.Is(err, pgx.ErrNoRows) {
		return Version{}, versionNotFound()
	}
	if err != nil {
		return Version{}, fmt.Errorf("files: get version: %w", err)
	}
	return versionFrom(v), nil
}

// CurrentVersion returns the current version of a file.
func (s *Service) CurrentVersion(ctx context.Context, nodeID uuid.UUID) (Version, error) {
	v, err := s.st.Queries().GetCurrentVersion(ctx, nodeID)
	if errors.Is(err, pgx.ErrNoRows) {
		return Version{}, fileNotFound()
	}
	if err != nil {
		return Version{}, fmt.Errorf("files: current version: %w", err)
	}
	return versionFrom(v), nil
}

// Versions is GET /v1/files/{id}/versions, newest first.
func (s *Service) Versions(ctx context.Context, p auth.Principal, nodeID uuid.UUID) ([]VersionView, error) {
	n, err := s.Authorize(ctx, p, nodeID, AccessRead)
	if err != nil {
		return nil, err
	}
	if n.Kind != KindFile {
		return nil, fileNotFound()
	}
	rows, err := s.st.Queries().ListVersions(ctx, nodeID)
	if err != nil {
		return nil, fmt.Errorf("files: list versions: %w", err)
	}
	out := make([]VersionView, 0, len(rows))
	for _, r := range rows {
		out = append(out, VersionView{
			Version: versionFrom(r), Device: r.Device, CreatedBy: r.CreatedBy,
			Current: n.CurrentVersionID != nil && *n.CurrentVersionID == r.ID,
		})
	}
	return out, nil
}

// RestoreVersion is POST /v1/files/{id}/versions/{version_id}/restore. The old content becomes
// a new version.
func (s *Service) RestoreVersion(ctx context.Context, p auth.Principal, nodeID, versionID uuid.UUID) (Version, error) {
	n, err := s.Authorize(ctx, p, nodeID, AccessWrite)
	if err != nil {
		return Version{}, err
	}
	if n.Kind != KindFile {
		return Version{}, fileNotFound()
	}
	var out Version
	err = s.st.InTx(ctx, func(tx pgx.Tx, q *db.Queries) error {
		if err := lockSpace(ctx, q, n.SpaceID); err != nil {
			return err
		}
		cur, err := q.GetNode(ctx, nodeID)
		if errors.Is(err, pgx.ErrNoRows) || (err == nil && cur.TrashedAt != nil) {
			return nodeNotFound()
		}
		if err != nil {
			return fmt.Errorf("files: get node: %w", err)
		}
		old, err := q.GetVersion(ctx, versionID)
		if errors.Is(err, pgx.ErrNoRows) || (err == nil && old.NodeID != nodeID) {
			return versionNotFound()
		}
		if err != nil {
			return fmt.Errorf("files: get version: %w", err)
		}
		if err := s.ClaimBlob(ctx, tx, old.BlobSha256, old.Size); err != nil {
			return err
		}
		_, v, err := s.addVersion(ctx, tx, q, nodeFrom(cur), newVersion{
			sha: old.BlobSha256, size: old.Size, mime: old.Mime, mtime: old.ClientMtime, createdBy: p.UserID,
		})
		out = v
		return err
	})
	if err != nil {
		return Version{}, err
	}
	return out, nil
}

// PruneVersions keeps the newest keep versions of each file, at most limit deletions per call, and
// deletes blobs that nothing references any more. Appends node_updated per file. P02 part B schedules it.
func (s *Service) PruneVersions(ctx context.Context, keep, limit int) (pruned int, err error) {
	rows, err := s.st.Queries().ListPrunableVersions(ctx, db.ListPrunableVersionsParams{Keep: int32(keep), PageLimit: int32(limit)})
	if err != nil {
		return 0, fmt.Errorf("files: prunable versions: %w", err)
	}
	// Rows come ordered by node: one transaction per file.
	for start := 0; start < len(rows); {
		end := start
		for end < len(rows) && rows[end].NodeID == rows[start].NodeID {
			end++
		}
		group := rows[start:end]
		start = end
		n, err := s.pruneFile(ctx, group)
		if err != nil {
			return pruned, err
		}
		pruned += n
	}
	return pruned, nil
}

// pruneFile deletes the given versions of one file, then releases the blobs they used.
func (s *Service) pruneFile(ctx context.Context, group []db.ListPrunableVersionsRow) (int, error) {
	nodeID := group[0].NodeID
	ids := make([]uuid.UUID, 0, len(group))
	for _, r := range group {
		ids = append(ids, r.ID)
	}
	deleted := 0
	err := s.st.InTx(ctx, func(tx pgx.Tx, q *db.Queries) error {
		n, err := q.GetNode(ctx, nodeID)
		if errors.Is(err, pgx.ErrNoRows) {
			return nil // purged meanwhile, with its versions
		}
		if err != nil {
			return fmt.Errorf("files: get node: %w", err)
		}
		if err := lockSpace(ctx, q, n.SpaceID); err != nil {
			return err
		}
		if err := q.DeleteVersions(ctx, ids); err != nil {
			return fmt.Errorf("files: delete versions: %w", err)
		}
		if _, err := changes.Append(ctx, tx, n.SpaceID, nodeID, changes.NodeUpdated); err != nil {
			return err
		}
		deleted = len(ids)
		return nil
	})
	if err != nil || deleted == 0 {
		return 0, err
	}
	seen := map[string]bool{}
	for _, r := range group {
		if seen[r.BlobSha256] {
			continue
		}
		seen[r.BlobSha256] = true
		if _, err := s.ReleaseBlob(ctx, r.BlobSha256); err != nil {
			return deleted, err
		}
	}
	return deleted, nil
}

func versionNotFound() error {
	return apperr.New(apperr.NotFound, "version_not_found", "no such version of this file")
}

func fileNotFound() error { return apperr.New(apperr.NotFound, "file_not_found", "no such file") }
