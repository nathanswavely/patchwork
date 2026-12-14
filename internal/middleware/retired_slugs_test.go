package middleware

import (
	"io/fs"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"testing"

	patchwork "github.com/patchwork-toolkit/patchwork"
	"github.com/patchwork-toolkit/patchwork/internal/database"
)

func openRetiredSlugTestDB(t *testing.T) *database.DB {
	t.Helper()
	migrations, err := fs.Sub(patchwork.MigrationsFS, "migrations")
	if err != nil {
		t.Fatalf("migrations sub: %v", err)
	}
	db, err := database.Open(filepath.Join(t.TempDir(), "retired.db"), migrations)
	if err != nil {
		t.Fatalf("open db: %v", err)
	}
	t.Cleanup(func() {
		if err := db.Close(); err != nil {
			t.Errorf("close db: %v", err)
		}
	})
	return db
}

func seedRetiredSlugNode(t *testing.T, db *database.DB, ownerID, id, currentSlug, oldSlug, visibility, status string, removedAt any) {
	t.Helper()
	if _, err := db.Exec(
		`INSERT INTO nodes (id, owner_id, name, slug, description, node_type, visibility, membership_policy, status, removed_at)
		 VALUES (?, ?, ?, ?, '', 'leaf', ?, 'open', ?, ?)`,
		id, ownerID, "Patch "+id, currentSlug, visibility, status, removedAt,
	); err != nil {
		t.Fatalf("insert node %s: %v", id, err)
	}
	if _, err := db.Exec(
		`INSERT INTO node_slug_history (slug, node_id) VALUES (?, ?)`,
		oldSlug, id,
	); err != nil {
		t.Fatalf("insert slug history %s: %v", oldSlug, err)
	}
}

func TestRetiredSlugs_SkipsRemovedPatches(t *testing.T) {
	db := openRetiredSlugTestDB(t)

	const ownerID = "u-retired-slug-owner"
	if _, err := db.Exec(
		`INSERT INTO users (id, username, display_name, role) VALUES (?, 'slug-owner', 'Slug Owner', 'member')`,
		ownerID,
	); err != nil {
		t.Fatalf("insert owner user: %v", err)
	}

	seedRetiredSlugNode(t, db, ownerID, "n-active", "active-now", "active-old", "public", "active", nil)
	seedRetiredSlugNode(t, db, ownerID, "n-unclaimed", "unclaimed-now", "unclaimed-old", "public", "unclaimed", nil)
	seedRetiredSlugNode(t, db, ownerID, "n-archived", "archived-now", "archived-old", "public", "archived", nil)
	seedRetiredSlugNode(t, db, ownerID, "n-private", "private-now", "private-old", "private", "active", nil)
	seedRetiredSlugNode(t, db, ownerID, "n-removed", "removed-now", "removed-old", "public", "active", "2026-12-01T00:00:00.000Z")

	// CurrentSlugFor resolves active, unclaimed, private and archived patches
	// for in-place API/embed path rewrites (where downstream handlers enforce
	// auth and archived-for-admin behavior), and hides removed ones.
	if got := CurrentSlugFor(db, "active-old"); got != "active-now" {
		t.Errorf("active patch: CurrentSlugFor = %q, want active-now", got)
	}
	if got := CurrentSlugFor(db, "unclaimed-old"); got != "unclaimed-now" {
		t.Errorf("unclaimed patch: CurrentSlugFor = %q, want unclaimed-now", got)
	}
	if got := CurrentSlugFor(db, "archived-old"); got != "archived-now" {
		t.Errorf("archived patch: CurrentSlugFor = %q, want archived-now", got)
	}
	if got := CurrentSlugFor(db, "private-old"); got != "private-now" {
		t.Errorf("private patch: CurrentSlugFor = %q, want private-now", got)
	}
	if got := CurrentSlugFor(db, "removed-old"); got != "" {
		t.Errorf("removed patch: CurrentSlugFor = %q, want empty", got)
	}

	// PublicCurrentSlugFor only resolves public active/unclaimed patches.
	if got := PublicCurrentSlugFor(db, "active-old"); got != "active-now" {
		t.Errorf("active patch: PublicCurrentSlugFor = %q, want active-now", got)
	}
	if got := PublicCurrentSlugFor(db, "unclaimed-old"); got != "unclaimed-now" {
		t.Errorf("unclaimed patch: PublicCurrentSlugFor = %q, want unclaimed-now", got)
	}
	for _, oldSlug := range []string{"archived-old", "private-old", "removed-old"} {
		if got := PublicCurrentSlugFor(db, oldSlug); got != "" {
			t.Errorf("%s: PublicCurrentSlugFor = %q, want empty", oldSlug, got)
		}
	}

	var seenPath string
	h := RetiredSlugs(db, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		seenPath = r.URL.Path
		w.WriteHeader(http.StatusOK)
	}))

	// Public active and unclaimed patches redirect /patches/<old-slug> -> /patches/<new-slug>.
	for _, tc := range []struct {
		oldSlug string
		wantLoc string
	}{
		{"active-old", "/patches/active-now"},
		{"unclaimed-old", "/patches/unclaimed-now"},
	} {
		for _, method := range []string{http.MethodGet, http.MethodHead} {
			w := httptest.NewRecorder()
			h.ServeHTTP(w, httptest.NewRequest(method, "/patches/"+tc.oldSlug, nil))
			if w.Code != http.StatusFound {
				t.Errorf("%s %s: got status %d, want 302", method, tc.oldSlug, w.Code)
			}
			if loc := w.Header().Get("Location"); loc != tc.wantLoc {
				t.Errorf("%s %s: Location = %q, want %q", method, tc.oldSlug, loc, tc.wantLoc)
			}
		}
	}

	// Private, archived, and moderator-removed patches must NOT redirect or
	// disclose their current slug to unauthenticated /patches/<old-slug> callers.
	for _, oldSlug := range []string{"private-old", "archived-old", "removed-old"} {
		for _, method := range []string{http.MethodGet, http.MethodHead} {
			w := httptest.NewRecorder()
			h.ServeHTTP(w, httptest.NewRequest(method, "/patches/"+oldSlug, nil))
			if w.Code != http.StatusOK {
				t.Errorf("%s %s: got status %d (Location=%q), want 200 pass-through without redirect", method, oldSlug, w.Code, w.Header().Get("Location"))
			}
			if loc := w.Header().Get("Location"); loc != "" {
				t.Errorf("%s %s: unexpected Location header %q", method, oldSlug, loc)
			}
		}
	}

	// In-place API rewrites still follow renames for private and archived
	// patches so downstream handlers can enforce auth and archived-for-admin.
	for _, tc := range []struct {
		oldPath  string
		wantPath string
	}{
		{"/api/v1/nodes/private-old", "/api/v1/nodes/private-now"},
		{"/api/v1/nodes/archived-old", "/api/v1/nodes/archived-now"},
		{"/api/v1/nodes/removed-old", "/api/v1/nodes/removed-old"},
	} {
		seenPath = ""
		w := httptest.NewRecorder()
		h.ServeHTTP(w, httptest.NewRequest(http.MethodGet, tc.oldPath, nil))
		if seenPath != tc.wantPath {
			t.Errorf("API rewrite %s: saw %q, want %q", tc.oldPath, seenPath, tc.wantPath)
		}
	}
}
