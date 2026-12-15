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

func seedRetiredSlugNode(t *testing.T, db *database.DB, ownerID, id, currentSlug, oldSlug, status string, removedAt any) {
	t.Helper()
	if _, err := db.Exec(
		`INSERT INTO nodes (id, owner_id, name, slug, description, node_type, visibility, membership_policy, status, removed_at)
		 VALUES (?, ?, ?, ?, '', 'leaf', 'public', 'open', ?, ?)`,
		id, ownerID, "Patch "+id, currentSlug, status, removedAt,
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

	seedRetiredSlugNode(t, db, ownerID, "n-active", "active-now", "active-old", "active", nil)
	seedRetiredSlugNode(t, db, ownerID, "n-unclaimed", "unclaimed-now", "unclaimed-old", "unclaimed", nil)
	seedRetiredSlugNode(t, db, ownerID, "n-archived", "archived-now", "archived-old", "archived", nil)
	seedRetiredSlugNode(t, db, ownerID, "n-removed", "removed-now", "removed-old", "active", "2026-12-01T00:00:00.000Z")

	// CurrentSlugFor resolves active, unclaimed and archived patches, and hides
	// removed ones. An archived patch keeps leading on: its page answers its own
	// admins with the "patch archived" notice and is a 404 to everyone else.
	if got := CurrentSlugFor(db, "active-old"); got != "active-now" {
		t.Errorf("active patch: CurrentSlugFor = %q, want active-now", got)
	}
	if got := CurrentSlugFor(db, "unclaimed-old"); got != "unclaimed-now" {
		t.Errorf("unclaimed patch: CurrentSlugFor = %q, want unclaimed-now", got)
	}
	if got := CurrentSlugFor(db, "archived-old"); got != "archived-now" {
		t.Errorf("archived patch: CurrentSlugFor = %q, want archived-now", got)
	}
	if got := CurrentSlugFor(db, "removed-old"); got != "" {
		t.Errorf("removed patch: CurrentSlugFor = %q, want empty", got)
	}

	h := RetiredSlugs(db, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusOK)
	}))

	// Active, unclaimed and archived patches still redirect /patches/<old-slug> -> /patches/<new-slug>.
	for _, tc := range []struct {
		oldSlug string
		wantLoc string
	}{
		{"active-old", "/patches/active-now"},
		{"unclaimed-old", "/patches/unclaimed-now"},
		{"archived-old", "/patches/archived-now"},
	} {
		w := httptest.NewRecorder()
		h.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/patches/"+tc.oldSlug, nil))
		if w.Code != http.StatusFound {
			t.Errorf("%s: got status %d, want 302", tc.oldSlug, w.Code)
		}
		if loc := w.Header().Get("Location"); loc != tc.wantLoc {
			t.Errorf("%s: Location = %q, want %q", tc.oldSlug, loc, tc.wantLoc)
		}
	}

	// A moderator-removed patch must NOT redirect or disclose its current slug.
	for _, oldSlug := range []string{"removed-old"} {
		w := httptest.NewRecorder()
		h.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "/patches/"+oldSlug, nil))
		if w.Code != http.StatusOK {
			t.Errorf("%s: got status %d (Location=%q), want 200 pass-through without redirect", oldSlug, w.Code, w.Header().Get("Location"))
		}
		if loc := w.Header().Get("Location"); loc != "" {
			t.Errorf("%s: unexpected Location header %q", oldSlug, loc)
		}
	}
}
