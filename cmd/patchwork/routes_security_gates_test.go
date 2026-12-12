package main

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/patchwork-toolkit/patchwork/internal/auth"
)

// TestBuildRoutes_SudoRequiredGates verifies against the real buildRoutes mux
// that every SudoRequired-wrapped route rejects an otherwise-authorized caller
// who has no active step-up window with 403 (sudo_required / passkey_required),
// and that routine admin routes do NOT require step-up.
func TestBuildRoutes_SudoRequiredGates(t *testing.T) {
	f := newRouteFixture(t)

	// owner already owns and administers gallery-row and has a credential row
	// seeded by newRouteFixture; create a fresh session with NO sudo window.
	ownerID := f.ids["users"]
	ownerNoSudo, err := auth.CreateSession(f.db, ownerID, "127.0.0.1", "sudo-gate-test")
	if err != nil {
		t.Fatalf("create owner session: %v", err)
	}

	// Instance admin WITH a credential (so WriteSudoRequired emits "sudo_required")
	// and NO sudo window.
	adminID := auth.NewUUIDv7()
	f.exec(t, `INSERT INTO users (id, username, display_name, role, email) VALUES (?, 'admin-nosudo', 'Admin NoSudo', 'admin', 'admin-nosudo@example.com')`, adminID)
	f.exec(t, `INSERT INTO credentials (id, user_id, credential_id, public_key) VALUES (?, ?, ?, ?)`,
		auth.NewUUIDv7(), adminID, []byte("admin-cred-id"), []byte("admin-pub-key"))
	adminNoSudo, err := auth.CreateSession(f.db, adminID, "127.0.0.1", "sudo-gate-test")
	if err != nil {
		t.Fatalf("create admin session: %v", err)
	}

	// Instance admin WITHOUT any credential (so WriteSudoRequired emits "passkey_required").
	noPasskeyAdminID := auth.NewUUIDv7()
	f.exec(t, `INSERT INTO users (id, username, display_name, role, email) VALUES (?, 'admin-nopasskey', 'Admin NoPasskey', 'admin', 'admin-nopasskey@example.com')`, noPasskeyAdminID)
	adminNoPasskey, err := auth.CreateSession(f.db, noPasskeyAdminID, "127.0.0.1", "sudo-gate-test")
	if err != nil {
		t.Fatalf("create no-passkey admin session: %v", err)
	}

	byKey := map[string]route{}
	for _, rt := range f.routes {
		byKey[rt.Method+" "+rt.Pattern] = rt
	}

	// All 11 SudoRequired-wrapped routes in cmd/patchwork/routes.go.
	sudoCases := []struct {
		key   string
		token string
	}{
		{"PUT /api/v1/nodes/{slug}/successor", ownerNoSudo},
		{"POST /api/v1/nodes/{slug}/attestations", ownerNoSudo},
		{"PATCH /api/v1/nodes/{slug}/attestation-names/{id}", ownerNoSudo},
		{"POST /api/v1/nodes/{slug}/attestations/{id}/strike", ownerNoSudo},
		{"POST /api/v1/nodes/{slug}/amendment-attestations", ownerNoSudo},
		{"DELETE /api/v1/users/me", ownerNoSudo},
		{"GET /api/v1/admin/export", adminNoSudo},
		{"PUT /api/v1/admin/users/{id}/email", adminNoSudo},
		{"POST /api/v1/admin/attestation", adminNoSudo},
		{"POST /api/v1/admin/native-apps", adminNoSudo},
		{"POST /api/v1/admin/wipe", adminNoSudo},
	}

	for _, tc := range sudoCases {
		rt, ok := byKey[tc.key]
		if !ok {
			t.Fatalf("expected route %s to be registered in buildRoutes", tc.key)
		}
		t.Run("requires-sudo "+tc.key, func(t *testing.T) {
			status, body := f.call(t, rt, tc.token)
			if status != http.StatusForbidden {
				t.Fatalf("%s without sudo: got %d, want 403 (%s)", tc.key, status, snippet(body))
			}
			var payload map[string]string
			if err := json.Unmarshal([]byte(body), &payload); err != nil {
				t.Fatalf("%s without sudo: non-JSON 403 body %q", tc.key, snippet(body))
			}
			if payload["code"] != "sudo_required" && payload["code"] != "passkey_required" {
				t.Errorf("%s without sudo: got code=%q, want sudo_required or passkey_required (body: %s)", tc.key, payload["code"], snippet(body))
			}
		})
	}

	// Passkey-less admin gets passkey_required on a SudoRequired route.
	t.Run("passkey-required GET /api/v1/admin/export", func(t *testing.T) {
		rt := byKey["GET /api/v1/admin/export"]
		status, body := f.call(t, rt, adminNoPasskey)
		if status != http.StatusForbidden {
			t.Fatalf("got %d, want 403 (%s)", status, snippet(body))
		}
		var payload map[string]string
		if err := json.Unmarshal([]byte(body), &payload); err != nil {
			t.Fatalf("non-JSON body %q", snippet(body))
		}
		if payload["code"] != "passkey_required" {
			t.Errorf("got code=%q, want passkey_required", payload["code"])
		}
	})

	// Conditional step-up on role promotion via PATCH /api/v1/admin/users/{id}.
	t.Run("conditional-sudo PATCH /api/v1/admin/users/{id} promote", func(t *testing.T) {
		path := f.fill(t, "/api/v1/admin/users/{id}")
		r := httptest.NewRequest(http.MethodPatch, path, bytes.NewReader([]byte(`{"role":"admin"}`)))
		r.Header.Set("Content-Type", "application/json")
		r.Header.Set("X-Patchwork-Request", "true")
		r.AddCookie(&http.Cookie{Name: auth.CookieName, Value: adminNoSudo})
		w := httptest.NewRecorder()
		f.mux.ServeHTTP(w, r)
		if w.Code != http.StatusForbidden {
			t.Fatalf("promote without sudo: got %d, want 403 (%s)", w.Code, snippet(w.Body.String()))
		}
		var payload map[string]string
		if err := json.Unmarshal(w.Body.Bytes(), &payload); err != nil || payload["code"] != "sudo_required" {
			t.Errorf("promote without sudo: want code=sudo_required, got %s", snippet(w.Body.String()))
		}
	})

	// Routine admin routes must NOT require step-up (docs/adr/017).
	routineCases := []struct {
		key  string
		body string
	}{
		{"PATCH /api/v1/admin/settings", `{"name":"Updated Quilt"}`},
		{"DELETE /api/v1/admin/native-apps/{id}", ""},
	}
	for _, tc := range routineCases {
		rt, ok := byKey[tc.key]
		if !ok {
			t.Fatalf("expected route %s to be registered in buildRoutes", tc.key)
		}
		t.Run("no-sudo "+tc.key, func(t *testing.T) {
			path := f.fill(t, rt.Pattern)
			r := httptest.NewRequest(rt.Method, path, strings.NewReader(tc.body))
			r.Header.Set("Content-Type", "application/json")
			r.Header.Set("X-Patchwork-Request", "true")
			r.AddCookie(&http.Cookie{Name: auth.CookieName, Value: adminNoSudo})
			w := httptest.NewRecorder()
			f.mux.ServeHTTP(w, r)

			var payload map[string]any
			_ = json.Unmarshal(w.Body.Bytes(), &payload)
			if payload["code"] == "sudo_required" || payload["code"] == "passkey_required" {
				t.Fatalf("%s unexpectedly demanded step-up: %d %s", tc.key, w.Code, snippet(w.Body.String()))
			}
			if w.Code != http.StatusOK {
				t.Errorf("%s without sudo: got %d, want 200 (%s)", tc.key, w.Code, snippet(w.Body.String()))
			}
		})
	}
}

// TestBuildRoutes_AdminGetRoutesRequireAdmin walks every GET /api/v1/admin/*
// route on the real buildRoutes mux and verifies that anonymous callers get 401
// and signed-in non-admin callers get 403 (from AdminRequired, not SudoRequired).
func TestBuildRoutes_AdminGetRoutesRequireAdmin(t *testing.T) {
	f := newRouteFixture(t)

	var walked int
	for _, rt := range f.routes {
		if rt.Method != http.MethodGet || !strings.HasPrefix(rt.Pattern, "/api/v1/admin/") {
			continue
		}
		walked++
		key := rt.Method + " " + rt.Pattern

		t.Run("anonymous "+key, func(t *testing.T) {
			status, body := f.call(t, rt, "")
			if status != http.StatusUnauthorized {
				t.Errorf("%s answered anonymous caller with %d, want 401 (%s)", key, status, snippet(body))
			}
		})

		t.Run("non-admin "+key, func(t *testing.T) {
			status, body := f.call(t, rt, f.outsiderToken)
			if status != http.StatusForbidden {
				t.Errorf("%s answered non-admin caller with %d, want 403 (%s)", key, status, snippet(body))
			}
			var payload map[string]string
			if json.Unmarshal([]byte(body), &payload) == nil {
				if payload["code"] == "sudo_required" || payload["code"] == "passkey_required" {
					t.Errorf("%s refused non-admin via sudo gate instead of AdminRequired (%s)", key, snippet(body))
				}
			}
		})
	}

	if walked < 20 {
		t.Fatalf("only %d GET /api/v1/admin/* routes were walked, expected at least 20", walked)
	}
}
