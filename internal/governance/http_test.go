package governance_test

import (
	"bytes"
	"compress/gzip"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/patchwork-toolkit/patchwork/internal/governance"
)

func TestGitHTTPHandler_InfoRefs(t *testing.T) {
	dir := tempDataDir(t)

	// Init instance repo and fork for a node.
	if err := governance.InitInstanceRepo(dir); err != nil {
		t.Fatalf("init: %v", err)
	}
	nodeID := "test-node-http"
	if err := governance.ForkForNode(dir, nodeID, "casual"); err != nil {
		t.Fatalf("fork: %v", err)
	}
	governance.SetDataDir(dir)
	defer governance.SetDataDir("")

	handler := governance.GitHTTPHandler(func(_ *http.Request, slug string) string {
		if slug == "test-patch" {
			return nodeID
		}
		return ""
	})

	req := httptest.NewRequest("GET", "/api/v1/nodes/test-patch/governance.git/info/refs?service=git-upload-pack", nil)
	w := httptest.NewRecorder()
	handler.ServeHTTP(w, req)

	if w.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d: %s", w.Code, w.Body.String())
	}

	ct := w.Header().Get("Content-Type")
	if ct != "application/x-git-upload-pack-advertisement" {
		t.Errorf("expected git content type, got %s", ct)
	}

	body := w.Body.String()
	if !strings.Contains(body, "git-upload-pack") {
		t.Errorf("response should contain service header, got: %s", body[:min(100, len(body))])
	}
	if !strings.Contains(body, "refs/heads/") {
		t.Errorf("response should contain refs, got: %s", body[:min(200, len(body))])
	}
}

func TestGitHTTPHandler_InfoRefs_NotFound(t *testing.T) {
	dir := tempDataDir(t)
	governance.SetDataDir(dir)
	defer governance.SetDataDir("")

	handler := governance.GitHTTPHandler(func(_ *http.Request, _ string) string {
		return "" // not found
	})

	req := httptest.NewRequest("GET", "/api/v1/nodes/nonexistent/governance.git/info/refs?service=git-upload-pack", nil)
	w := httptest.NewRecorder()
	handler.ServeHTTP(w, req)

	if w.Code != http.StatusNotFound {
		t.Errorf("expected 404, got %d", w.Code)
	}
}

func TestGitHTTPHandler_InfoRefs_WrongService(t *testing.T) {
	dir := tempDataDir(t)
	if err := governance.InitInstanceRepo(dir); err != nil {
		t.Fatalf("init: %v", err)
	}
	nodeID := "test-node-svc"
	governance.ForkForNode(dir, nodeID, "casual")
	governance.SetDataDir(dir)
	defer governance.SetDataDir("")

	handler := governance.GitHTTPHandler(func(_ *http.Request, _ string) string {
		return nodeID
	})

	req := httptest.NewRequest("GET", "/api/v1/nodes/test/governance.git/info/refs?service=git-receive-pack", nil)
	w := httptest.NewRecorder()
	handler.ServeHTTP(w, req)

	if w.Code != http.StatusForbidden {
		t.Errorf("expected 403 for receive-pack, got %d", w.Code)
	}
}

func TestGitHTTPHandler_InvalidPath(t *testing.T) {
	handler := governance.GitHTTPHandler(func(_ *http.Request, _ string) string { return "x" })

	req := httptest.NewRequest("GET", "/api/v1/nodes/test/bad-path", nil)
	w := httptest.NewRecorder()
	handler.ServeHTTP(w, req)

	if w.Code != http.StatusBadRequest {
		t.Errorf("expected 400 for bad path, got %d", w.Code)
	}
}

// tempDataDir is defined in governance_test.go (same package)

// A caller the authorizer turns down gets the same 404 as a caller who named
// a patch that does not exist — on both halves of the transport, since
// git-upload-pack is reachable without ever asking for the ref advertisement
// (docs/adr/110).
func TestGitHTTPHandler_RefusedCallerGetsNothing(t *testing.T) {
	dir := tempDataDir(t)
	if err := governance.InitInstanceRepo(dir); err != nil {
		t.Fatalf("init: %v", err)
	}
	nodeID := "test-node-refused"
	if err := governance.ForkForNode(dir, nodeID, "casual"); err != nil {
		t.Fatalf("fork: %v", err)
	}
	governance.SetDataDir(dir)
	defer governance.SetDataDir("")

	// The repo is right there on disk; the authorizer is the only thing
	// standing between it and the caller.
	handler := governance.GitHTTPHandler(func(_ *http.Request, _ string) string { return "" })

	for _, probe := range []struct {
		name   string
		method string
		path   string
	}{
		{"info/refs", "GET", "/api/v1/nodes/test-patch/governance.git/info/refs?service=git-upload-pack"},
		{"git-upload-pack", "POST", "/api/v1/nodes/test-patch/governance.git/git-upload-pack"},
	} {
		req := httptest.NewRequest(probe.method, probe.path, strings.NewReader(""))
		w := httptest.NewRecorder()
		handler.ServeHTTP(w, req)

		if w.Code != http.StatusNotFound {
			t.Errorf("%s: expected 404 for a refused caller, got %d", probe.name, w.Code)
		}
		if strings.Contains(w.Body.String(), "refs/heads/") {
			t.Errorf("%s: refused caller was handed refs: %s", probe.name, w.Body.String())
		}
	}
}

// TestGitHTTPHandler_UploadPackRejectsGzipBomb verifies Finding #24:
// handleUploadPack caps both raw and decompressed request sizes so a tiny
// gzip bomb cannot exhaust server memory.
func TestGitHTTPHandler_UploadPackRejectsGzipBomb(t *testing.T) {
	dir := tempDataDir(t)
	if err := governance.InitInstanceRepo(dir); err != nil {
		t.Fatalf("init: %v", err)
	}
	nodeID := "test-node-gzip-bomb"
	if err := governance.ForkForNode(dir, nodeID, "casual"); err != nil {
		t.Fatalf("fork: %v", err)
	}
	governance.SetDataDir(dir)
	defer governance.SetDataDir("")

	h := governance.GitHTTPHandler(func(_ *http.Request, _ string) string { return nodeID })

	// 10 MiB of zeroes compresses to ~10 KiB — well under the 2 MiB raw cap,
	// well over the 8 MiB decompressed cap.
	var gzBuf bytes.Buffer
	gz := gzip.NewWriter(&gzBuf)
	chunk := make([]byte, 64*1024)
	for i := 0; i < 160; i++ {
		if _, err := gz.Write(chunk); err != nil {
			t.Fatalf("gzip write: %v", err)
		}
	}
	if err := gz.Close(); err != nil {
		t.Fatalf("gzip close: %v", err)
	}

	req := httptest.NewRequest("POST", "/api/v1/nodes/test-patch/governance.git/git-upload-pack", bytes.NewReader(gzBuf.Bytes()))
	req.Header.Set("Content-Encoding", "gzip")
	w := httptest.NewRecorder()
	h.ServeHTTP(w, req)

	if w.Code != http.StatusRequestEntityTooLarge {
		t.Fatalf("gzip bomb status = %d, want 413 (%s)", w.Code, w.Body.String())
	}

	// Oversized uncompressed body (> 2 MiB) is also refused with 413.
	rawOversized := bytes.NewReader(make([]byte, 2*1024*1024+16))
	req2 := httptest.NewRequest("POST", "/api/v1/nodes/test-patch/governance.git/git-upload-pack", rawOversized)
	w2 := httptest.NewRecorder()
	h.ServeHTTP(w2, req2)

	if w2.Code != http.StatusRequestEntityTooLarge {
		t.Fatalf("oversized raw body status = %d, want 413 (%s)", w2.Code, w2.Body.String())
	}
}
