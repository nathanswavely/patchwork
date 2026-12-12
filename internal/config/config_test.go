package config

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func writeConfig(t *testing.T, content string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "patchwork.yaml")
	if err := os.WriteFile(path, []byte(content), 0600); err != nil {
		t.Fatal(err)
	}
	return path
}

func TestLoadMissingFileError(t *testing.T) {
	_, err := Load(filepath.Join(t.TempDir(), "nope.yaml"))
	if err == nil {
		t.Fatal("expected error for missing config")
	}
	if !strings.Contains(err.Error(), "patchwork.yaml.example") {
		t.Errorf("error should point at the example file, got: %v", err)
	}
}

func TestSMTPPassFromEnv(t *testing.T) {
	t.Setenv("PATCHWORK_SMTP_PASS", "env-secret")
	cfg, err := Load(writeConfig(t, `
instance:
  name: "Test"
smtp:
  host: "smtp.example.com"
  pass: "yaml-secret"
`))
	if err != nil {
		t.Fatal(err)
	}
	if cfg.SMTP.Pass != "env-secret" {
		t.Errorf("SMTP.Pass = %q, want env override", cfg.SMTP.Pass)
	}
}

func TestPortAndDBPathFromEnv(t *testing.T) {
	t.Setenv("PATCHWORK_HOST", "127.0.0.1")
	t.Setenv("PATCHWORK_PORT", "8190")
	t.Setenv("PATCHWORK_DB_PATH", "data/e2e/patchwork.db")
	cfg, err := Load(writeConfig(t, `
instance:
  name: "Test"
server:
  port: "8080"
database:
  path: "data/patchwork.db"
`))
	if err != nil {
		t.Fatal(err)
	}
	if cfg.Server.Port != "8190" {
		t.Errorf("Server.Port = %q, want env override", cfg.Server.Port)
	}
	if cfg.Server.Host != "127.0.0.1" {
		t.Errorf("Server.Host = %q, want env override", cfg.Server.Host)
	}
	if got := cfg.Server.Addr(); got != "127.0.0.1:8190" {
		t.Errorf("Server.Addr() = %q, want host joined to port", got)
	}
	if cfg.Database.Path != "data/e2e/patchwork.db" {
		t.Errorf("Database.Path = %q, want env override", cfg.Database.Path)
	}
}

func TestPortAndDBPathKeepYAMLWhenEnvUnset(t *testing.T) {
	cfg, err := Load(writeConfig(t, `
instance:
  name: "Test"
server:
  port: "8080"
database:
  path: "data/patchwork.db"
`))
	if err != nil {
		t.Fatal(err)
	}
	if cfg.Server.Port != "8080" || cfg.Database.Path != "data/patchwork.db" {
		t.Errorf("empty env should leave YAML values, got port %q db %q", cfg.Server.Port, cfg.Database.Path)
	}
}

func TestWarningsForExampleDomain(t *testing.T) {
	cfg, err := Load(writeConfig(t, `
instance:
  name: "Test"
  domain: "patchwork.example.com"
`))
	if err != nil {
		t.Fatal(err)
	}
	if len(cfg.Warnings()) == 0 {
		t.Error("expected a warning for the example domain")
	}
}

func TestWarningsForLocalhostFederation(t *testing.T) {
	cfg, err := Load(writeConfig(t, `
instance:
  name: "Test"
  domain: "localhost:8080"
federation:
  enabled: true
`))
	if err != nil {
		t.Fatal(err)
	}
	found := false
	for _, w := range cfg.Warnings() {
		if strings.Contains(w, "federation") {
			found = true
		}
	}
	if !found {
		t.Error("expected a federation warning for localhost domain")
	}
}

func TestNoWarningsForRealConfig(t *testing.T) {
	cfg, err := Load(writeConfig(t, `
instance:
  name: "Test"
  domain: "quilt.example.org"
geographic:
  timezone: "America/New_York"
federation:
  enabled: true
`))
	if err != nil {
		t.Fatal(err)
	}
	if ws := cfg.Warnings(); len(ws) != 0 {
		t.Errorf("expected no warnings, got %v", ws)
	}
}

func TestTimezoneResolves(t *testing.T) {
	cfg, err := Load(writeConfig(t, `
instance:
  name: "Test"
geographic:
  timezone: "America/New_York"
`))
	if err != nil {
		t.Fatal(err)
	}
	if got := cfg.Location().String(); got != "America/New_York" {
		t.Errorf("Location() = %s, want America/New_York", got)
	}
}

// A misspelled zone is invisible until an imported calendar is hours
// off, so it has to fail where a config error is still readable.
func TestTimezoneRejectsNonsense(t *testing.T) {
	for _, bad := range []string{"America/Lancaster", "EST-5", "Eastern Standard Time"} {
		_, err := Load(writeConfig(t, `
instance:
  name: "Test"
geographic:
  timezone: "`+bad+`"
`))
		if err == nil {
			t.Errorf("timezone %q was accepted", bad)
			continue
		}
		if !strings.Contains(err.Error(), "geographic.timezone") {
			t.Errorf("error for %q should name the field, got: %v", bad, err)
		}
	}
}

// Unset is UTC, which is what an instance that has configured nothing
// already had.
func TestTimezoneDefaultsToUTCAndWarns(t *testing.T) {
	cfg, err := Load(writeConfig(t, `
instance:
  name: "Test"
  domain: "quilt.example.org"
`))
	if err != nil {
		t.Fatal(err)
	}
	if cfg.Location() != time.UTC {
		t.Errorf("Location() = %v, want UTC", cfg.Location())
	}
	found := false
	for _, w := range cfg.Warnings() {
		if strings.Contains(w, "geographic.timezone") {
			found = true
		}
	}
	if !found {
		t.Errorf("expected a timezone warning, got %v", cfg.Warnings())
	}
}

// bootstrap_token lives under instance: in the struct (yaml:"bootstrap_token"
// on the Instance type), and patchwork.yaml.example documents it there too
// (docs/adr/070). This guards against the field and its documentation
// drifting apart again — Load uses yaml.Unmarshal without KnownFields, so a
// key documented under the wrong top-level section is silently dropped
// rather than rejected.
func TestExampleBootstrapTokenRoundTrips(t *testing.T) {
	exampleData, err := os.ReadFile(filepath.Join("..", "..", "patchwork.yaml.example"))
	if err != nil {
		t.Fatal(err)
	}

	const commented = `# bootstrap_token: "a-long-random-string"`
	if !strings.Contains(string(exampleData), commented) {
		t.Fatalf("patchwork.yaml.example no longer has the commented bootstrap_token line under instance:; update this test to match")
	}
	content := strings.Replace(string(exampleData), commented, `bootstrap_token: "x"`, 1)

	cfg, err := Load(writeConfig(t, content))
	if err != nil {
		t.Fatal(err)
	}
	if cfg.Instance.BootstrapToken != "x" {
		t.Errorf("Instance.BootstrapToken = %q, want %q — bootstrap_token must live under instance: in patchwork.yaml.example", cfg.Instance.BootstrapToken, "x")
	}
}

// A config that names no host listens on every interface, exactly as it did
// before server.host existed, so no deployment changes behaviour on upgrade.
func TestNoHostMeansEveryInterface(t *testing.T) {
	t.Setenv("PATCHWORK_HOST", "")
	cfg, err := Load(writeConfig(t, `
instance:
  name: "Test"
server:
  port: "8080"
`))
	if err != nil {
		t.Fatal(err)
	}
	if cfg.Server.Host != "" {
		t.Errorf("Server.Host = %q, want empty", cfg.Server.Host)
	}
	if got := cfg.Server.Addr(); got != ":8080" {
		t.Errorf("Server.Addr() = %q, want \":8080\"", got)
	}
	if got := cfg.Server.ProbeHost(); got != "127.0.0.1" {
		t.Errorf("Server.ProbeHost() = %q, want loopback for a wildcard bind", got)
	}
}

// instance.short_domain is printed into short links and QR codes
// (docs/adr/2026-12-06-a-short-domain-is-a-way-in.md), so it is a bare
// hostname or the server does not start.
func TestShortDomain(t *testing.T) {
	load := func(short string) (*Config, error) {
		return Load(writeConfig(t, "instance:\n  name: Test\n  domain: quilt.example\n  short_domain: \""+short+"\"\n"))
	}
	cfg, err := load(" Short.Example ")
	if err != nil {
		t.Fatalf("a hostname should load: %v", err)
	}
	if cfg.Instance.ShortDomain != "short.example" {
		t.Errorf("normalized short domain: %q", cfg.Instance.ShortDomain)
	}
	if cfg, err := load(""); err != nil || cfg.Instance.ShortDomain != "" {
		t.Errorf("unset should load empty: %v", err)
	}
	for _, bad := range []string{"https://short.example", "short.example/x", "short", "short.example:8443", "quilt.example", "QUILT.example", "sh ort.example"} {
		if _, err := load(bad); err == nil {
			t.Errorf("%q should be refused", bad)
		}
	}
}

// instance.release_source is fetched by the server and linked for admins
// (docs/adr/2026-12-09-a-release-is-news-for-admins-and-a-page-for-everyone-else.md),
// so only an http(s) address is accepted, and none means the project's own.
func TestReleaseSource(t *testing.T) {
	load := func(source string) (*Config, error) {
		return Load(writeConfig(t, "instance:\n  name: Test\n  domain: quilt.example\n  release_source: \""+source+"\"\n"))
	}
	cfg, err := load("")
	if err != nil {
		t.Fatal(err)
	}
	if got := cfg.Instance.ReleaseSourceURL(); got != DefaultReleaseSource {
		t.Errorf("unset should mean the project's releases, got %q", got)
	}
	fork := "https://github.com/a-fork/patchwork/releases/latest/download/release.json"
	cfg, err = load(fork)
	if err != nil || cfg.Instance.ReleaseSourceURL() != fork {
		t.Errorf("a fork's source: %v, %q", err, cfg.Instance.ReleaseSourceURL())
	}
	for _, bad := range []string{"file:///etc/passwd", "javascript:alert(1)", "releases.example/release.json"} {
		if _, err := load(bad); err == nil {
			t.Errorf("%q was accepted", bad)
		}
	}
}
