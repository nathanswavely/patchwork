package middleware

import (
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

func parseCSPDirectives(t *testing.T, csp string) map[string]string {
	t.Helper()
	dirs := map[string]string{}
	for _, raw := range strings.Split(csp, ";") {
		entry := strings.TrimSpace(raw)
		if entry == "" {
			continue
		}
		name, value, _ := strings.Cut(entry, " ")
		name = strings.ToLower(strings.TrimSpace(name))
		value = strings.TrimSpace(value)
		if _, dup := dirs[name]; dup {
			t.Errorf("duplicate CSP directive %q in %q", name, csp)
		}
		dirs[name] = value
	}
	return dirs
}

func TestNoFramingForbidsFramingTheApp(t *testing.T) {
	h := NoFraming(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { _, _ = w.Write([]byte("app")) }))
	w := httptest.NewRecorder()
	h.ServeHTTP(w, httptest.NewRequest("GET", "/patches/the-selvage", nil))

	if got := w.Header().Get("X-Frame-Options"); got != "DENY" {
		t.Errorf("X-Frame-Options = %q, want DENY", got)
	}
	if got := w.Header().Get("X-Content-Type-Options"); got != "nosniff" {
		t.Errorf("X-Content-Type-Options = %q, want nosniff", got)
	}
	if got := w.Header().Get("Referrer-Policy"); got != "strict-origin-when-cross-origin" {
		t.Errorf("Referrer-Policy = %q, want strict-origin-when-cross-origin", got)
	}

	csp := w.Header().Get("Content-Security-Policy")
	dirs := parseCSPDirectives(t, csp)

	want := map[string]string{
		"default-src":     "'self'",
		"script-src":      "'self'",
		"worker-src":      "'self'",
		"style-src":       "'self' 'unsafe-inline'",
		"img-src":         "'self' data: blob: https:",
		"font-src":        "'self' data:",
		"connect-src":     "'self' https:",
		"object-src":      "'none'",
		"base-uri":        "'none'",
		"form-action":     "'self'",
		"frame-ancestors": "'none'",
	}
	for k, v := range want {
		if got, ok := dirs[k]; !ok {
			t.Errorf("CSP missing directive %q (got %q)", k, csp)
		} else if got != v {
			t.Errorf("CSP directive %s = %q, want %q", k, got, v)
		}
	}
	if len(dirs) != len(want) {
		t.Errorf("CSP has %d directives, want %d: %q", len(dirs), len(want), csp)
	}

	for _, forbidden := range []string{"unsafe-inline", "unsafe-eval"} {
		if strings.Contains(dirs["script-src"], forbidden) {
			t.Errorf("script-src must not allow %q: %q", forbidden, dirs["script-src"])
		}
	}
}

// TestSPAIndexHasNoInlineScripts pins the contract between NoFraming's
// `script-src 'self'` policy and the SPA entry point: web/index.html must not
// carry any inline <script> body, and the pre-paint theme initializer must live
// in web/public/theme-init.js so Vite copies it to /theme-init.js.
func TestSPAIndexHasNoInlineScripts(t *testing.T) {
	indexPath := filepath.Join("..", "..", "web", "index.html")
	rawIndex, err := os.ReadFile(indexPath)
	if err != nil {
		t.Fatalf("read %s: %v", indexPath, err)
	}
	indexHTML := string(rawIndex)

	scriptRe := regexp.MustCompile(`(?is)<script([^>]*)>(.*?)</script>`)
	matches := scriptRe.FindAllStringSubmatch(indexHTML, -1)
	if len(matches) == 0 {
		t.Fatal("web/index.html has no <script> tags")
	}

	var srcs []string
	srcRe := regexp.MustCompile(`(?i)\bsrc\s*=\s*"([^"]+)"`)
	for _, m := range matches {
		attrs, body := m[1], strings.TrimSpace(m[2])
		if body != "" {
			t.Errorf("web/index.html contains an inline <script> body, which script-src 'self' would block: %q", body)
		}
		sm := srcRe.FindStringSubmatch(attrs)
		if sm == nil {
			t.Errorf("web/index.html <script%s> has no src attribute", attrs)
			continue
		}
		srcs = append(srcs, sm[1])
	}

	wantSrcs := []string{"/theme-init.js", "/src/main.js"}
	if len(srcs) != len(wantSrcs) {
		t.Fatalf("web/index.html script srcs = %v, want %v", srcs, wantSrcs)
	}
	for i, want := range wantSrcs {
		if srcs[i] != want {
			t.Errorf("web/index.html script[%d] src = %q, want %q", i, srcs[i], want)
		}
	}

	themeInitPath := filepath.Join("..", "..", "web", "public", "theme-init.js")
	rawThemeInit, err := os.ReadFile(themeInitPath)
	if err != nil {
		t.Fatalf("read %s: %v", themeInitPath, err)
	}
	themeInit := string(rawThemeInit)
	for _, want := range []string{"patchwork-theme", "prefers-color-scheme: dark", "setAttribute('data-theme', theme)"} {
		if !strings.Contains(themeInit, want) {
			t.Errorf("%s is missing %q", themeInitPath, want)
		}
	}
}
