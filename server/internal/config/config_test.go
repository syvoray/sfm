// SPDX-License-Identifier: Apache-2.0
// Copyright 2026 The Syvoray File Master Authors

package config_test

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"maps"
	"net/netip"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/syvoray/sfm/server/internal/config"
)

const validDB = "postgres://sfm:hunter2@db:5432/sfm?sslmode=disable"

func env(m map[string]string) func(string) string {
	return func(k string) string { return m[k] }
}

// validKey is the standard base64 of the bytes 0x00 to 0x1f.
const validKey = "AAECAwQFBgcICQoLDA0ODxAREhMUFRYXGBkaGxwdHh8="

func keyBytes() []byte {
	b := make([]byte, 32)
	for i := range b {
		b[i] = byte(i)
	}
	return b
}

// required returns the variables without which Load fails, plus extra.
func required(extra map[string]string) map[string]string {
	m := map[string]string{"SFM_DATABASE_URL": validDB, "SFM_SECRET_KEY": validKey}
	for k, v := range extra {
		m[k] = v
	}
	return m
}

func TestLoadDefaults(t *testing.T) {
	got, err := config.Load(env(required(nil)))
	if err != nil {
		t.Fatal(err)
	}
	want := config.Config{
		HTTPAddr: ":8080", MetricsAddr: "", DatabaseURL: validDB,
		DBConnectTimeout: 30 * time.Second, AutoMigrate: true,
		LogLevel: slog.LevelInfo, LogFormat: "json", ShutdownTimeout: 15 * time.Second,
		SecretKey: config.Secret(keyBytes()), DataDir: "/var/lib/sfm", MaxUploadBytes: 53687091200,
		AccessTokenTTL: 15 * time.Minute, RefreshTokenTTL: 1440 * time.Hour, ContentURLTTL: 6 * time.Hour,
		UploadTTL: 168 * time.Hour, TrashRetention: 720 * time.Hour, VersionKeep: 10,
		ProbeConcurrency: 2, ToolTimeout: 2 * time.Minute, ToolMemoryMB: 2048,
		AIExternal: "allow", AILocalHosts: "", AIBootstrapFile: "", AIHealthInterval: 15 * time.Second,
		TikaURL: "http://tika:9998", VisionMaxPDFPages: 50, MediaMaxAnalyzed: 4 * time.Hour, NoteMaxDuration: 10 * time.Minute,
		QdrantHost: "qdrant", QdrantPort: 6334, QdrantPrefix: "sfm", SearchRerankCandidates: 64,
	}
	if got != want {
		t.Errorf("got %+v\nwant %+v", got, want)
	}
}

func TestLoadOverrides(t *testing.T) {
	got, err := config.Load(env(required(map[string]string{
		"SFM_HTTP_ADDR": "127.0.0.1:9000", "SFM_METRICS_ADDR": ":9090",
		"SFM_DB_CONNECT_TIMEOUT": "5s", "SFM_AUTO_MIGRATE": "false",
		"SFM_LOG_LEVEL": "debug", "SFM_LOG_FORMAT": "text", "SFM_SHUTDOWN_TIMEOUT": "1m",
		"SFM_DATA_DIR": "/srv/sfm", "SFM_MAX_UPLOAD_BYTES": "1048576",
		"SFM_ACCESS_TOKEN_TTL": "5m", "SFM_REFRESH_TOKEN_TTL": "24h", "SFM_CONTENT_URL_TTL": "1h",
		"SFM_UPLOAD_TTL": "48h", "SFM_TRASH_RETENTION": "240h", "SFM_VERSION_KEEP": "3",
		"SFM_TRUSTED_PROXIES": " 10.0.0.0/8, 192.168.1.10 ,fd00::/8",
	})))
	if err != nil {
		t.Fatal(err)
	}
	want := config.Config{
		HTTPAddr: "127.0.0.1:9000", MetricsAddr: ":9090", DatabaseURL: validDB,
		DBConnectTimeout: 5 * time.Second, AutoMigrate: false,
		LogLevel: slog.LevelDebug, LogFormat: "text", ShutdownTimeout: time.Minute,
		SecretKey: config.Secret(keyBytes()), TrustedProxies: "10.0.0.0/8,192.168.1.10/32,fd00::/8",
		DataDir: "/srv/sfm", MaxUploadBytes: 1048576,
		AccessTokenTTL: 5 * time.Minute, RefreshTokenTTL: 24 * time.Hour, ContentURLTTL: time.Hour,
		UploadTTL: 48 * time.Hour, TrashRetention: 240 * time.Hour, VersionKeep: 3,
		ProbeConcurrency: 2, ToolTimeout: 2 * time.Minute, ToolMemoryMB: 2048,
		AIExternal: "allow", AILocalHosts: "", AIBootstrapFile: "", AIHealthInterval: 15 * time.Second,
		TikaURL: "http://tika:9998", VisionMaxPDFPages: 50, MediaMaxAnalyzed: 4 * time.Hour, NoteMaxDuration: 10 * time.Minute,
		QdrantHost: "qdrant", QdrantPort: 6334, QdrantPrefix: "sfm", SearchRerankCandidates: 64,
	}
	if got != want {
		t.Errorf("got %+v\nwant %+v", got, want)
	}
}

func TestLoadRejectsBadValues(t *testing.T) {
	cases := []struct{ name, key, val string }{
		{"missing database url", "SFM_DATABASE_URL", ""},
		{"non-postgres scheme", "SFM_DATABASE_URL", "mysql://sfm:hunter2@db/sfm"},
		{"http addr without port", "SFM_HTTP_ADDR", "localhost"},
		{"metrics addr without port", "SFM_METRICS_ADDR", "localhost"},
		{"unknown log level", "SFM_LOG_LEVEL", "loud"},
		{"unknown log format", "SFM_LOG_FORMAT", "xml"},
		{"unparsable duration", "SFM_SHUTDOWN_TIMEOUT", "soon"},
		{"non-positive duration", "SFM_DB_CONNECT_TIMEOUT", "0s"},
		{"unparsable bool", "SFM_AUTO_MIGRATE", "maybe"},
		{"missing secret key", "SFM_SECRET_KEY", ""},
		{"secret key not base64", "SFM_SECRET_KEY", "not base64!"},
		{"secret key of 16 bytes", "SFM_SECRET_KEY", "AAECAwQFBgcICQoLDA0ODw=="},
		{"proxy given as a host name", "SFM_TRUSTED_PROXIES", "proxy.local"},
		{"proxy prefix longer than the address", "SFM_TRUSTED_PROXIES", "10.0.0.0/33"},
		{"relative data dir", "SFM_DATA_DIR", "data"},
		{"zero max upload", "SFM_MAX_UPLOAD_BYTES", "0"},
		{"max upload with a unit", "SFM_MAX_UPLOAD_BYTES", "50GiB"},
		{"non-positive token ttl", "SFM_ACCESS_TOKEN_TTL", "0s"},
		{"unparsable retention", "SFM_TRASH_RETENTION", "30d"},
		{"zero versions kept", "SFM_VERSION_KEEP", "0"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			m := required(nil)
			m[tc.key] = tc.val
			_, err := config.Load(env(m))
			var ce *config.Error
			if !errors.As(err, &ce) {
				t.Fatalf("err = %v, want *config.Error", err)
			}
			if ce.Var != tc.key {
				t.Errorf("Var = %q, want %q", ce.Var, tc.key)
			}
			if !strings.HasPrefix(err.Error(), "invalid configuration: "+tc.key+": ") {
				t.Errorf("message = %q", err.Error())
			}
			if strings.Contains(err.Error(), "hunter2") || strings.Contains(err.Error(), validKey) {
				t.Errorf("error leaks a secret: %v", err)
			}
		})
	}
}

func TestTrustedProxiesPrefixes(t *testing.T) {
	cfg, err := config.Load(env(required(map[string]string{"SFM_TRUSTED_PROXIES": "10.1.2.3/8,::1"})))
	if err != nil {
		t.Fatal(err)
	}
	want := []netip.Prefix{netip.MustParsePrefix("10.0.0.0/8"), netip.MustParsePrefix("::1/128")}
	if got := cfg.TrustedProxies.Prefixes(); cfg.TrustedProxies != "10.0.0.0/8,::1/128" || !slices.Equal(got, want) {
		t.Errorf("TrustedProxies = %q, Prefixes() = %v", cfg.TrustedProxies, got)
	}
	if got := config.Proxies("").Prefixes(); len(got) != 0 {
		t.Errorf("no proxies: Prefixes() = %v", got)
	}
}

func TestDatabaseURLIsCheckedBeforeTheSecretKey(t *testing.T) {
	_, err := config.Load(env(map[string]string{}))
	var ce *config.Error
	if !errors.As(err, &ce) || ce.Var != "SFM_DATABASE_URL" {
		t.Errorf("err = %v, want the SFM_DATABASE_URL error first", err)
	}
}

func TestSecretKeyIsNeverPrinted(t *testing.T) {
	cfg, err := config.Load(env(required(nil)))
	if err != nil {
		t.Fatal(err)
	}
	var logs bytes.Buffer
	slog.New(slog.NewJSONHandler(&logs, nil)).Info("config", "cfg", cfg, "key", cfg.SecretKey)
	asJSON, _ := json.Marshal(cfg)
	out := fmt.Sprintf("%v %+v %#v %s %q %x", cfg, cfg, cfg, cfg.SecretKey, cfg.SecretKey, cfg.SecretKey) +
		logs.String() + string(asJSON)
	if strings.Contains(out, validKey) || strings.Contains(out, string(keyBytes())) ||
		strings.Contains(out, "000102030405") {
		t.Errorf("the key leaks:\n%s", out)
	}
	if !strings.Contains(out, "REDACTED") {
		t.Errorf("want REDACTED in place of the key:\n%s", out)
	}
	if !bytes.Equal([]byte(cfg.SecretKey), keyBytes()) {
		t.Error("[]byte(SecretKey) must give the decoded key")
	}
}

func TestRedactedDatabaseURL(t *testing.T) {
	got := config.Config{DatabaseURL: validDB}.RedactedDatabaseURL()
	if want := "postgres://sfm:REDACTED@db:5432/sfm?sslmode=disable"; got != want {
		t.Errorf("got %q, want %q", got, want)
	}
	if got := (config.Config{DatabaseURL: "::not a url::"}).RedactedDatabaseURL(); got != "<redacted>" {
		t.Errorf("unparsable URL: got %q, want <redacted>", got)
	}
}

// pgx also takes the password, and the client key's password, as query parameters.
func TestRedactedDatabaseURLHidesQueryPasswords(t *testing.T) {
	got := config.Config{DatabaseURL: "postgres://sfm@db:5432/sfm?password=hunter2&sslmode=disable&sslpassword=keypass"}.RedactedDatabaseURL()
	if want := "postgres://sfm@db:5432/sfm?password=REDACTED&sslmode=disable&sslpassword=REDACTED"; got != want {
		t.Errorf("got %q, want %q", got, want)
	}
}

func TestLoadWorkerSettings(t *testing.T) {
	base := map[string]string{"SFM_DATABASE_URL": validDB, "SFM_SECRET_KEY": "BwcHBwcHBwcHBwcHBwcHBwcHBwcHBwcHBwcHBwcHBwc="}
	got, err := config.Load(env(base))
	if err != nil {
		t.Fatal(err)
	}
	if got.ProbeConcurrency != 2 || got.ToolTimeout != 2*time.Minute || got.ToolMemoryMB != 2048 ||
		got.TrashRetention != 720*time.Hour || got.VersionKeep != 10 {
		t.Errorf("defaults: %+v", got)
	}
	over := maps.Clone(base)
	maps.Copy(over, map[string]string{"SFM_PROBE_CONCURRENCY": "4", "SFM_TOOL_TIMEOUT": "30s", "SFM_TOOL_MEMORY_MB": "0"})
	if got, err := config.Load(env(over)); err != nil || got.ProbeConcurrency != 4 || got.ToolTimeout != 30*time.Second || got.ToolMemoryMB != 0 {
		t.Errorf("overrides: %+v, %v", got, err)
	}
	for _, bad := range []struct{ key, val string }{
		{"SFM_PROBE_CONCURRENCY", "0"}, {"SFM_PROBE_CONCURRENCY", "65"}, {"SFM_PROBE_CONCURRENCY", "two"},
		{"SFM_TOOL_TIMEOUT", "0s"}, {"SFM_TOOL_TIMEOUT", "soon"}, {"SFM_TOOL_MEMORY_MB", "-1"},
	} {
		m := maps.Clone(base)
		m[bad.key] = bad.val
		var ce *config.Error
		if _, err := config.Load(env(m)); !errors.As(err, &ce) || ce.Var != bad.key {
			t.Errorf("%s=%s: err = %v", bad.key, bad.val, err)
		}
	}
}

func aiEnv(extra map[string]string) map[string]string {
	m := map[string]string{
		"SFM_DATABASE_URL": validDB,
		"SFM_SECRET_KEY":   base64.StdEncoding.EncodeToString(bytes.Repeat([]byte{7}, 32)),
	}
	for k, v := range extra {
		m[k] = v
	}
	return m
}

func TestLoadAIDefaults(t *testing.T) {
	got, err := config.Load(env(aiEnv(nil)))
	if err != nil {
		t.Fatal(err)
	}
	if got.AIExternal != "allow" || got.AILocalHosts != "" || got.AIBootstrapFile != "" || got.AIHealthInterval != 15*time.Second {
		t.Errorf("AI defaults = %q %q %q %v", got.AIExternal, got.AILocalHosts, got.AIBootstrapFile, got.AIHealthInterval)
	}
}

func TestLoadAIOverrides(t *testing.T) {
	got, err := config.Load(env(aiEnv(map[string]string{
		"SFM_AI_EXTERNAL": "deny", "SFM_AI_LOCAL_HOSTS": "gpu.corp.example,100.64.0.0/10",
		"SFM_AI_BOOTSTRAP_FILE": "/etc/sfm/ai.yaml", "SFM_AI_HEALTH_INTERVAL": "5s",
	})))
	if err != nil {
		t.Fatal(err)
	}
	if got.AIExternal != "deny" || got.AILocalHosts != "gpu.corp.example,100.64.0.0/10" ||
		got.AIBootstrapFile != "/etc/sfm/ai.yaml" || got.AIHealthInterval != 5*time.Second {
		t.Errorf("got %+v", got)
	}
}

func TestLoadRejectsBadAIValues(t *testing.T) {
	cases := []struct{ key, val string }{
		{"SFM_AI_EXTERNAL", "maybe"},
		{"SFM_AI_EXTERNAL", "DENY"},
		{"SFM_AI_LOCAL_HOSTS", "10.0.0.0/33"},
		{"SFM_AI_LOCAL_HOSTS", "a,,b"},
		{"SFM_AI_HEALTH_INTERVAL", "0s"},
		{"SFM_AI_HEALTH_INTERVAL", "soon"},
	}
	for _, tc := range cases {
		_, err := config.Load(env(aiEnv(map[string]string{tc.key: tc.val})))
		var ce *config.Error
		if !errors.As(err, &ce) || ce.Var != tc.key {
			t.Errorf("%s=%q: err = %v, want a config.Error for %s", tc.key, tc.val, err, tc.key)
			continue
		}
		if strings.Contains(err.Error(), tc.val) {
			t.Errorf("%s: the message repeats the value: %v", tc.key, err)
		}
	}
}

// ingestionEnv is the smallest valid environment plus over. The required variables are the ones the
// existing TestLoadDefaults sets (SFM_DATABASE_URL from P01, SFM_SECRET_KEY from P02).
func ingestionEnv(over map[string]string) func(string) string {
	m := map[string]string{
		"SFM_DATABASE_URL": validDB,
		"SFM_SECRET_KEY":   base64.StdEncoding.EncodeToString(bytes.Repeat([]byte{7}, 32)),
	}
	maps.Copy(m, over)
	return env(m)
}

func TestLoadIngestionDefaults(t *testing.T) {
	c, err := config.Load(ingestionEnv(nil))
	if err != nil {
		t.Fatal(err)
	}
	if c.TikaURL != "http://tika:9998" || c.VisionMaxPDFPages != 50 ||
		c.MediaMaxAnalyzed != 4*time.Hour || c.NoteMaxDuration != 10*time.Minute {
		t.Errorf("got TikaURL=%q VisionMaxPDFPages=%d MediaMaxAnalyzed=%v NoteMaxDuration=%v",
			c.TikaURL, c.VisionMaxPDFPages, c.MediaMaxAnalyzed, c.NoteMaxDuration)
	}
}

func TestLoadIngestionOverrides(t *testing.T) {
	c, err := config.Load(ingestionEnv(map[string]string{
		"SFM_TIKA_URL": "https://tika.internal:9443", "SFM_VISION_MAX_PDF_PAGES": "0",
		"SFM_MEDIA_MAX_ANALYZED": "90m", "SFM_NOTE_MAX_DURATION": "30s",
	}))
	if err != nil {
		t.Fatal(err)
	}
	if c.TikaURL != "https://tika.internal:9443" || c.VisionMaxPDFPages != 0 ||
		c.MediaMaxAnalyzed != 90*time.Minute || c.NoteMaxDuration != 30*time.Second {
		t.Errorf("got %q %d %v %v", c.TikaURL, c.VisionMaxPDFPages, c.MediaMaxAnalyzed, c.NoteMaxDuration)
	}
}

func TestLoadIngestionRejectsBadValues(t *testing.T) {
	cases := []struct{ key, val string }{
		{"SFM_TIKA_URL", "tika:9998"},
		{"SFM_TIKA_URL", "ftp://tika:9998"},
		{"SFM_TIKA_URL", "http://"},
		{"SFM_VISION_MAX_PDF_PAGES", "-1"},
		{"SFM_VISION_MAX_PDF_PAGES", "1001"},
		{"SFM_VISION_MAX_PDF_PAGES", "many"},
		{"SFM_MEDIA_MAX_ANALYZED", "0s"},
		{"SFM_MEDIA_MAX_ANALYZED", "soon"},
		{"SFM_NOTE_MAX_DURATION", "-1m"},
	}
	for _, tc := range cases {
		t.Run(tc.key+"="+tc.val, func(t *testing.T) {
			_, err := config.Load(ingestionEnv(map[string]string{tc.key: tc.val}))
			var ce *config.Error
			if !errors.As(err, &ce) || ce.Var != tc.key {
				t.Fatalf("err = %v, want *config.Error for %s", err, tc.key)
			}
			if !strings.HasPrefix(err.Error(), "invalid configuration: "+tc.key+": ") {
				t.Errorf("message = %q", err.Error())
			}
		})
	}
}

func TestLoadQdrantAndSearch(t *testing.T) {
	cases := []struct {
		url, tlsVar string
		host        string
		port        int
		tls         bool
	}{
		{"qdrant:6334", "", "qdrant", 6334, false},
		{"qdrant.example.net:6334", "true", "qdrant.example.net", 6334, true},
		{"http://10.0.0.5:7334", "false", "10.0.0.5", 7334, false},
		{"https://qdrant.example.net:6334", "", "qdrant.example.net", 6334, true},
		{"[::1]:6334", "", "::1", 6334, false},
	}
	for _, tc := range cases {
		m := map[string]string{
			"SFM_DATABASE_URL": validDB, "SFM_QDRANT_URL": tc.url, "SFM_QDRANT_API_KEY": "k3y-must-not-leak",
			"SFM_QDRANT_PREFIX": "sfm_dev", "SFM_SEARCH_STRICT": "true",
			"SFM_SEARCH_RERANK_CANDIDATES": "30", "SFM_EMBED_DIMENSIONS": "1024",
		}
		if tc.tlsVar != "" {
			m["SFM_QDRANT_TLS"] = tc.tlsVar
		}
		got, err := config.Load(env(required(m)))
		if err != nil {
			t.Fatalf("%s: %v", tc.url, err)
		}
		if got.QdrantHost != tc.host || got.QdrantPort != tc.port || got.QdrantTLS != tc.tls {
			t.Errorf("%s: host %q port %d tls %v", tc.url, got.QdrantHost, got.QdrantPort, got.QdrantTLS)
		}
		if got.QdrantAPIKey != "k3y-must-not-leak" || got.QdrantPrefix != "sfm_dev" || !got.SearchStrict ||
			got.SearchRerankCandidates != 30 || got.EmbedDimensions != 1024 {
			t.Errorf("%s: got %+v", tc.url, got)
		}
	}
}

func TestLoadRejectsBadQdrantAndSearchValues(t *testing.T) {
	cases := []struct{ key, val string }{
		{"SFM_QDRANT_URL", "qdrant"},
		{"SFM_QDRANT_URL", "ftp://qdrant:6334"},
		{"SFM_QDRANT_URL", "qdrant:0"},
		{"SFM_QDRANT_URL", "qdrant:70000"},
		{"SFM_QDRANT_URL", "https://qdrant:6334/path"},
		{"SFM_QDRANT_URL", "qdrant/v1:6334"},
		{"SFM_QDRANT_TLS", "maybe"},
		{"SFM_QDRANT_PREFIX", "SFM"},
		{"SFM_QDRANT_PREFIX", "1sfm"},
		{"SFM_QDRANT_PREFIX", "sfm-dev"},
		{"SFM_QDRANT_PREFIX", strings.Repeat("a", 33)},
		{"SFM_SEARCH_STRICT", "maybe"},
		{"SFM_SEARCH_RERANK_CANDIDATES", "0"},
		{"SFM_SEARCH_RERANK_CANDIDATES", "257"},
		{"SFM_SEARCH_RERANK_CANDIDATES", "many"},
		{"SFM_EMBED_DIMENSIONS", "-1"},
		{"SFM_EMBED_DIMENSIONS", "16"},
		{"SFM_EMBED_DIMENSIONS", "9000"},
	}
	for _, tc := range cases {
		m := map[string]string{"SFM_DATABASE_URL": validDB, "SFM_QDRANT_API_KEY": "k3y-must-not-leak"}
		m[tc.key] = tc.val
		_, err := config.Load(env(required(m)))
		var ce *config.Error
		if !errors.As(err, &ce) || ce.Var != tc.key {
			t.Errorf("%s=%q: err = %v, want a config.Error for %s", tc.key, tc.val, err, tc.key)
			continue
		}
		if strings.Contains(err.Error(), "k3y-must-not-leak") {
			t.Errorf("%s=%q: the error leaks the API key: %v", tc.key, tc.val, err)
		}
	}
}

func TestLoadRejectsPlainURLWithTLS(t *testing.T) {
	_, err := config.Load(env(required(map[string]string{
		"SFM_DATABASE_URL": validDB, "SFM_QDRANT_URL": "http://qdrant:6334", "SFM_QDRANT_TLS": "true",
	})))
	var ce *config.Error
	if !errors.As(err, &ce) || ce.Var != "SFM_QDRANT_TLS" {
		t.Errorf("err = %v, want a config.Error for SFM_QDRANT_TLS (http:// says no TLS)", err)
	}
}

// The Qdrant API key prints as REDACTED wherever the configuration is formatted or logged.
func TestQdrantAPIKeyIsRedacted(t *testing.T) {
	got, err := config.Load(env(required(map[string]string{"SFM_QDRANT_API_KEY": "k3y-must-not-leak"})))
	if err != nil {
		t.Fatal(err)
	}
	if string(got.QdrantAPIKey) != "k3y-must-not-leak" {
		t.Fatalf("key = %q", string(got.QdrantAPIKey))
	}
	if s := fmt.Sprintf("%v %+v %#v", got, got, got); strings.Contains(s, "k3y-must-not-leak") {
		t.Errorf("the formatted configuration shows the key: %s", s)
	}
}
