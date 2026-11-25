// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 The Syvoray File Master Authors

// Package config loads the server configuration from SFM_* environment variables.
package config

import (
	"encoding/base64"
	"log/slog"
	"net"
	"net/url"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/syvoray/sfm/server/internal/ai/netguard"
)

// Config is the server configuration.
type Config struct {
	HTTPAddr         string        // SFM_HTTP_ADDR           default ":8080"
	MetricsAddr      string        // SFM_METRICS_ADDR        default ""  (metrics listener disabled)
	DatabaseURL      string        // SFM_DATABASE_URL        required; scheme postgres or postgresql
	DBConnectTimeout time.Duration // SFM_DB_CONNECT_TIMEOUT  default 30s; must be > 0
	AutoMigrate      bool          // SFM_AUTO_MIGRATE        default true
	LogLevel         slog.Level    // SFM_LOG_LEVEL           debug|info|warn|error; default info
	LogFormat        string        // SFM_LOG_FORMAT          json|text; default json
	ShutdownTimeout  time.Duration // SFM_SHUTDOWN_TIMEOUT    default 15s; must be > 0
	SecretKey        Secret        // SFM_SECRET_KEY          required; standard base64 of at least 32 bytes; holds the decoded bytes
	TrustedProxies   Proxies       // SFM_TRUSTED_PROXIES     default ""; comma-separated IP addresses or CIDR prefixes
	DataDir          string        // SFM_DATA_DIR            default "/var/lib/sfm"; must be an absolute path
	MaxUploadBytes   int64         // SFM_MAX_UPLOAD_BYTES    default 53687091200; must be > 0
	AccessTokenTTL   time.Duration // SFM_ACCESS_TOKEN_TTL    default 15m; must be > 0
	RefreshTokenTTL  time.Duration // SFM_REFRESH_TOKEN_TTL   default 1440h; must be > 0
	ContentURLTTL    time.Duration // SFM_CONTENT_URL_TTL     default 6h; must be > 0
	UploadTTL        time.Duration // SFM_UPLOAD_TTL          default 168h; must be > 0
	TrashRetention   time.Duration // SFM_TRASH_RETENTION     default 720h; must be > 0
	VersionKeep      int           // SFM_VERSION_KEEP        default 10; must be >= 1
	ProbeConcurrency int           // SFM_PROBE_CONCURRENCY   default 2; 1..64
	ToolTimeout      time.Duration // SFM_TOOL_TIMEOUT        default 2m; must be > 0
	ToolMemoryMB     int           // SFM_TOOL_MEMORY_MB      default 2048; 0 disables the limit
	AIExternal       string        // SFM_AI_EXTERNAL         allow|deny; default allow
	AILocalHosts     string        // SFM_AI_LOCAL_HOSTS      default ""; comma-separated host names, IP addresses and CIDR prefixes that count as local
	AIBootstrapFile  string        // SFM_AI_BOOTSTRAP_FILE   default "" (none); path of the AI bootstrap file
	AIHealthInterval time.Duration // SFM_AI_HEALTH_INTERVAL  default 15s; must be > 0

	TikaURL           string        // SFM_TIKA_URL              default "http://tika:9998"; http or https URL with a host
	VisionMaxPDFPages int           // SFM_VISION_MAX_PDF_PAGES  default 50; 0 to 1000 (0 turns scanned-page description off)
	MediaMaxAnalyzed  time.Duration // SFM_MEDIA_MAX_ANALYZED    default 4h; must be > 0
	NoteMaxDuration   time.Duration // SFM_NOTE_MAX_DURATION     default 10m; must be > 0

	QdrantHost             string // SFM_QDRANT_URL                default "qdrant:6334": host:port, http://host:port or https://host:port
	QdrantPort             int    //   (port of SFM_QDRANT_URL, 1 to 65535)
	QdrantTLS              bool   // SFM_QDRANT_TLS                default false; also true with an https:// URL
	QdrantAPIKey           Secret // SFM_QDRANT_API_KEY            default ""; never logged, never in an error
	QdrantPrefix           string // SFM_QDRANT_PREFIX             default "sfm"; ^[a-z][a-z0-9_]{0,31}$
	SearchStrict           bool   // SFM_SEARCH_STRICT             default false
	SearchRerankCandidates int    // SFM_SEARCH_RERANK_CANDIDATES  default 64; 1 to 256
	EmbedDimensions        int    // SFM_EMBED_DIMENSIONS          default 0 (the model's own); 0 or 32 to 8192
}

// Error reports one invalid or missing variable.
// Error() is "invalid configuration: <Var>: <Reason>" and never contains the variable's value.
type Error struct{ Var, Reason string }

func (e *Error) Error() string {
	return "invalid configuration: " + e.Var + ": " + e.Reason
}

// Load reads the configuration through getenv, applying defaults and validating every value.
func Load(getenv func(string) string) (Config, error) {
	var err error
	c := Config{}

	if c.HTTPAddr, err = address(getenv, "SFM_HTTP_ADDR", ":8080"); err != nil {
		return Config{}, err
	}
	// An empty SFM_METRICS_ADDR keeps the metrics listener disabled.
	if c.MetricsAddr, err = address(getenv, "SFM_METRICS_ADDR", ""); err != nil {
		return Config{}, err
	}
	if c.DatabaseURL, err = databaseURL(getenv("SFM_DATABASE_URL")); err != nil {
		return Config{}, err
	}
	if c.DBConnectTimeout, err = positiveDuration(getenv, "SFM_DB_CONNECT_TIMEOUT", 30*time.Second); err != nil {
		return Config{}, err
	}
	if c.AutoMigrate, err = boolean(getenv, "SFM_AUTO_MIGRATE", true); err != nil {
		return Config{}, err
	}
	if c.LogLevel, err = logLevel(getenv("SFM_LOG_LEVEL")); err != nil {
		return Config{}, err
	}
	if c.LogFormat, err = logFormat(getenv("SFM_LOG_FORMAT")); err != nil {
		return Config{}, err
	}
	if c.ShutdownTimeout, err = positiveDuration(getenv, "SFM_SHUTDOWN_TIMEOUT", 15*time.Second); err != nil {
		return Config{}, err
	}
	if c.SecretKey, err = secretKey(getenv("SFM_SECRET_KEY")); err != nil {
		return Config{}, err
	}
	if c.TrustedProxies, err = trustedProxies(getenv("SFM_TRUSTED_PROXIES")); err != nil {
		return Config{}, err
	}
	if c.DataDir, err = absolutePath(getenv, "SFM_DATA_DIR", "/var/lib/sfm"); err != nil {
		return Config{}, err
	}
	if c.MaxUploadBytes, err = atLeast(getenv, "SFM_MAX_UPLOAD_BYTES", 53687091200, 1); err != nil {
		return Config{}, err
	}
	durations := []struct {
		dst *time.Duration
		key string
		def time.Duration
	}{
		{&c.AccessTokenTTL, "SFM_ACCESS_TOKEN_TTL", 15 * time.Minute},
		{&c.RefreshTokenTTL, "SFM_REFRESH_TOKEN_TTL", 1440 * time.Hour},
		{&c.ContentURLTTL, "SFM_CONTENT_URL_TTL", 6 * time.Hour},
		{&c.UploadTTL, "SFM_UPLOAD_TTL", 168 * time.Hour},
		{&c.TrashRetention, "SFM_TRASH_RETENTION", 720 * time.Hour},
		{&c.ToolTimeout, "SFM_TOOL_TIMEOUT", 2 * time.Minute},
		{&c.AIHealthInterval, "SFM_AI_HEALTH_INTERVAL", 15 * time.Second},
		{&c.MediaMaxAnalyzed, "SFM_MEDIA_MAX_ANALYZED", 4 * time.Hour},
		{&c.NoteMaxDuration, "SFM_NOTE_MAX_DURATION", 10 * time.Minute},
	}
	for _, d := range durations {
		if *d.dst, err = positiveDuration(getenv, d.key, d.def); err != nil {
			return Config{}, err
		}
	}
	keep, err := atLeast(getenv, "SFM_VERSION_KEEP", 10, 1)
	if err != nil {
		return Config{}, err
	}
	c.VersionKeep = int(keep)
	concurrency, err := between(getenv, "SFM_PROBE_CONCURRENCY", 2, 1, 64)
	if err != nil {
		return Config{}, err
	}
	c.ProbeConcurrency = int(concurrency)
	memory, err := atLeast(getenv, "SFM_TOOL_MEMORY_MB", 2048, 0)
	if err != nil {
		return Config{}, err
	}
	c.ToolMemoryMB = int(memory)
	if c.AIExternal, err = aiExternal(getenv("SFM_AI_EXTERNAL")); err != nil {
		return Config{}, err
	}
	if c.AILocalHosts, err = aiLocalHosts(getenv("SFM_AI_LOCAL_HOSTS")); err != nil {
		return Config{}, err
	}
	c.AIBootstrapFile = getenv("SFM_AI_BOOTSTRAP_FILE")
	if c.TikaURL, err = httpURL(getenv, "SFM_TIKA_URL", "http://tika:9998"); err != nil {
		return Config{}, err
	}
	pages, err := between(getenv, "SFM_VISION_MAX_PDF_PAGES", 50, 0, 1000)
	if err != nil {
		return Config{}, err
	}
	c.VisionMaxPDFPages = int(pages)
	if err := c.loadIndex(getenv); err != nil {
		return Config{}, err
	}
	return c, nil
}

// loadIndex reads the variables of the index and the search (P06).
func (c *Config) loadIndex(getenv func(string) string) error {
	var https bool
	var err error
	if c.QdrantHost, c.QdrantPort, https, err = qdrantURL(getenv("SFM_QDRANT_URL")); err != nil {
		return err
	}
	tls, err := boolean(getenv, "SFM_QDRANT_TLS", false)
	if err != nil {
		return err
	}
	if tls && strings.HasPrefix(getenv("SFM_QDRANT_URL"), "http://") {
		return &Error{Var: "SFM_QDRANT_TLS", Reason: "cannot be true with an http:// SFM_QDRANT_URL; use https:// or leave the scheme out"}
	}
	c.QdrantTLS = tls || https
	c.QdrantAPIKey = Secret(getenv("SFM_QDRANT_API_KEY"))
	c.QdrantPrefix = getenv("SFM_QDRANT_PREFIX")
	if c.QdrantPrefix == "" {
		c.QdrantPrefix = "sfm"
	} else if !qdrantPrefix.MatchString(c.QdrantPrefix) {
		return &Error{Var: "SFM_QDRANT_PREFIX", Reason: "must be a lowercase letter followed by up to 31 lowercase letters, digits or underscores"}
	}
	if c.SearchStrict, err = boolean(getenv, "SFM_SEARCH_STRICT", false); err != nil {
		return err
	}
	candidates, err := between(getenv, "SFM_SEARCH_RERANK_CANDIDATES", 64, 1, 256)
	if err != nil {
		return err
	}
	c.SearchRerankCandidates = int(candidates)
	dims, err := between(getenv, "SFM_EMBED_DIMENSIONS", 0, 0, 8192)
	if err != nil || (dims != 0 && dims < 32) {
		return &Error{Var: "SFM_EMBED_DIMENSIONS", Reason: "must be 0 (the model's own) or a whole number from 32 to 8192"}
	}
	c.EmbedDimensions = int(dims)
	return nil
}

// qdrantPrefix is what SFM_QDRANT_PREFIX accepts.
var qdrantPrefix = regexp.MustCompile(`^[a-z][a-z0-9_]{0,31}$`)

// qdrantURL reads SFM_QDRANT_URL: host:port, or an http:// or https:// URL with nothing but a
// scheme, a host and a port; empty is qdrant:6334. https reports an https:// URL.
func qdrantURL(v string) (host string, port int, https bool, err error) {
	const key = "SFM_QDRANT_URL"
	bad := &Error{Var: key, Reason: "must be host:port, http://host:port or https://host:port, such as qdrant:6334"}
	if v == "" {
		return "qdrant", 6334, false, nil
	}
	hostPort := v
	if strings.HasPrefix(v, "http://") || strings.HasPrefix(v, "https://") {
		u, perr := url.Parse(v)
		if perr != nil || u.User != nil || (u.Path != "" && u.Path != "/") || u.RawQuery != "" || u.Fragment != "" || u.Opaque != "" {
			return "", 0, false, bad
		}
		hostPort, https = u.Host, u.Scheme == "https"
	} else if strings.Contains(v, "/") {
		return "", 0, false, bad // another scheme, or a path
	}
	h, p, serr := net.SplitHostPort(hostPort)
	if serr != nil || h == "" {
		return "", 0, false, bad
	}
	n, aerr := strconv.Atoi(p)
	if aerr != nil || n < 1 || n > 65535 {
		return "", 0, false, &Error{Var: key, Reason: "must have a port from 1 to 65535"}
	}
	return h, n, https, nil
}

// httpURL is an http or https URL with a host; empty is def.
func httpURL(getenv func(string) string, key, def string) (string, error) {
	v := getenv(key)
	if v == "" {
		return def, nil
	}
	u, err := url.Parse(v)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
		return "", &Error{Var: key, Reason: "must be an http or https URL with a host, such as http://tika:9998"}
	}
	return v, nil
}

// SecretQueryKeys are the URL query parameters through which pgx also takes secrets.
var SecretQueryKeys = []string{"password", "sslpassword"}

// RedactedDatabaseURL returns DatabaseURL with every password replaced by "REDACTED" (the one in
// the user part and the password and sslpassword query parameters), or "<redacted>" when the URL
// cannot be parsed.
func (c Config) RedactedDatabaseURL() string {
	u, err := url.Parse(c.DatabaseURL)
	if err != nil {
		return "<redacted>"
	}
	if u.User != nil {
		if _, has := u.User.Password(); has {
			u.User = url.UserPassword(u.User.Username(), "REDACTED")
		}
	}
	q := u.Query()
	changed := false
	for _, key := range SecretQueryKeys {
		if q.Has(key) {
			q.Set(key, "REDACTED")
			changed = true
		}
	}
	if changed {
		u.RawQuery = q.Encode()
	}
	return u.String()
}

func address(getenv func(string) string, key, def string) (string, error) {
	v := getenv(key)
	if v == "" {
		return def, nil
	}
	if _, _, err := net.SplitHostPort(v); err != nil {
		return "", &Error{Var: key, Reason: "must be host:port, such as :8080 or 127.0.0.1:8080"}
	}
	return v, nil
}

func databaseURL(v string) (string, error) {
	const key = "SFM_DATABASE_URL"
	if v == "" {
		return "", &Error{Var: key, Reason: "is required"}
	}
	u, err := url.Parse(v)
	if err != nil {
		return "", &Error{Var: key, Reason: "is not a valid URL"}
	}
	if u.Scheme != "postgres" && u.Scheme != "postgresql" {
		return "", &Error{Var: key, Reason: "scheme must be postgres or postgresql"}
	}
	if u.Host == "" {
		return "", &Error{Var: key, Reason: "must name a host"}
	}
	return v, nil
}

func positiveDuration(getenv func(string) string, key string, def time.Duration) (time.Duration, error) {
	v := getenv(key)
	if v == "" {
		return def, nil
	}
	d, err := time.ParseDuration(v)
	if err != nil {
		return 0, &Error{Var: key, Reason: "must be a duration such as 15s or 1m"}
	}
	if d <= 0 {
		return 0, &Error{Var: key, Reason: "must be greater than zero"}
	}
	return d, nil
}

func boolean(getenv func(string) string, key string, def bool) (bool, error) {
	v := getenv(key)
	if v == "" {
		return def, nil
	}
	b, err := strconv.ParseBool(v)
	if err != nil {
		return false, &Error{Var: key, Reason: "must be true or false"}
	}
	return b, nil
}

// minSecretKeyBytes is the shortest decoded SFM_SECRET_KEY Load accepts.
const minSecretKeyBytes = 32

func secretKey(v string) (Secret, error) {
	const key = "SFM_SECRET_KEY"
	if v == "" {
		return "", &Error{Var: key, Reason: "is required: 32 random bytes in standard base64, such as the output of openssl rand -base64 32"}
	}
	b, err := base64.StdEncoding.DecodeString(v)
	if err != nil {
		return "", &Error{Var: key, Reason: "is not standard base64"}
	}
	if len(b) < minSecretKeyBytes {
		return "", &Error{Var: key, Reason: "must decode to at least 32 bytes"}
	}
	return Secret(b), nil
}

func absolutePath(getenv func(string) string, key, def string) (string, error) {
	v := getenv(key)
	if v == "" {
		return def, nil
	}
	if !filepath.IsAbs(v) {
		return "", &Error{Var: key, Reason: "must be an absolute path"}
	}
	return v, nil
}

// between parses a base-10 integer from lowest to highest.
func between(getenv func(string) string, key string, def, lowest, highest int64) (int64, error) {
	v := getenv(key)
	if v == "" {
		return def, nil
	}
	n, err := strconv.ParseInt(v, 10, 64)
	if err != nil || n < lowest || n > highest {
		return 0, &Error{Var: key, Reason: "must be a whole number from " + strconv.FormatInt(lowest, 10) +
			" to " + strconv.FormatInt(highest, 10)}
	}
	return n, nil
}

// atLeast parses a base-10 integer no smaller than lowest.
func atLeast(getenv func(string) string, key string, def, lowest int64) (int64, error) {
	v := getenv(key)
	if v == "" {
		return def, nil
	}
	n, err := strconv.ParseInt(v, 10, 64)
	if err != nil || n < lowest {
		return 0, &Error{Var: key, Reason: "must be a whole number of at least " + strconv.FormatInt(lowest, 10)}
	}
	return n, nil
}

func logLevel(v string) (slog.Level, error) {
	switch v {
	case "", "info":
		return slog.LevelInfo, nil
	case "debug":
		return slog.LevelDebug, nil
	case "warn":
		return slog.LevelWarn, nil
	case "error":
		return slog.LevelError, nil
	}
	return 0, &Error{Var: "SFM_LOG_LEVEL", Reason: "must be one of debug, info, warn, error"}
}

func logFormat(v string) (string, error) {
	switch v {
	case "", "json":
		return "json", nil
	case "text":
		return "text", nil
	}
	return "", &Error{Var: "SFM_LOG_FORMAT", Reason: "must be json or text"}
}

func aiExternal(v string) (string, error) {
	switch v {
	case "", "allow":
		return "allow", nil
	case "deny":
		return "deny", nil
	}
	return "", &Error{Var: "SFM_AI_EXTERNAL", Reason: "must be allow or deny"}
}

func aiLocalHosts(v string) (string, error) {
	if _, err := netguard.ParseLocalHosts(v); err != nil {
		return "", &Error{Var: "SFM_AI_LOCAL_HOSTS",
			Reason: "must be a comma-separated list of host names, IP addresses and CIDR prefixes"}
	}
	return v, nil
}
