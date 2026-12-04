package main

import (
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"

	patchwork "github.com/patchwork-toolkit/patchwork"
	"github.com/patchwork-toolkit/patchwork/internal/ap"
	"github.com/patchwork-toolkit/patchwork/internal/auth"
	"github.com/patchwork-toolkit/patchwork/internal/database"
	"github.com/patchwork-toolkit/patchwork/internal/governance"
)

// A bare `seed` writes no sessions.
//
// The dev session tokens are constants in this package and printed in the
// README, so a seeded instance that wrote them by default handed instance
// admin to anyone who had read either and could reach the address. A hosted
// example quilt is exactly that instance. They are written only when asked
// for, and `make seed` and the e2e global setup ask.
func TestDevSessionsAreOptIn(t *testing.T) {
	bare, err := parseOptions(nil)
	if err != nil {
		t.Fatalf("parse no flags: %v", err)
	}
	if bare.devSessions {
		t.Fatal("a bare seed asks for dev sessions; their tokens are public, so the default must be none")
	}
	asked, err := parseOptions([]string{"-force", "-dev-sessions", "-db", "x.db"})
	if err != nil {
		t.Fatalf("parse -dev-sessions: %v", err)
	}
	if !asked.devSessions || !asked.force || asked.dbPath != "x.db" {
		t.Fatalf("parsed %+v from -force -dev-sessions -db x.db", asked)
	}
}

// Every caller that signs in with a dev token asks for the sessions. If one
// stopped asking, its first request would be a quiet 401 rather than a
// failure that names the flag, so the callers are held here instead.
func TestDevSessionCallersAskForThem(t *testing.T) {
	root := filepath.Join("..", "..")
	for _, c := range []struct{ file, want string }{
		{"Makefile", "go run ./cmd/seed/ -dev-sessions\n"},
		{"Makefile", "go run ./cmd/seed/ -force -dev-sessions\n"},
		{"web/e2e/global-setup.js", "-dev-sessions"},
	} {
		b := readFile(t, filepath.Join(root, c.file))
		if !strings.Contains(b, c.want) {
			t.Errorf("%s no longer contains %q; it signs in with dev-*-token and needs the seed to write them", c.file, c.want)
		}
	}
}

func TestWriteDevSessionsSignsInEveryRung(t *testing.T) {
	db, dataDir := freshSeedDB(t)
	s := newSeeder(db, dataDir, artsProfile())
	s.seedUsers()
	s.seedTags()
	s.seedNodes()
	s.seedMemberships()
	s.seedDevPersonas()
	s.seedJoinFlowPersona()

	if n := countRows(t, db, "sessions"); n != 0 {
		t.Fatalf("seeding wrote %d sessions before anyone asked for them", n)
	}

	writeDevSessions(db)
	for _, u := range devSessionTokens {
		user, err := auth.ValidateSession(db, u.token)
		if err != nil || user == nil {
			t.Errorf("%s does not sign in after writeDevSessions: %v", u.token, err)
			continue
		}
		if user.Email != u.email {
			t.Errorf("%s signs in as %s, want %s", u.token, user.Email, u.email)
		}
	}

	// Writing them twice (make seed-force on a seeded database) leaves one each.
	writeDevSessions(db)
	if n := countRows(t, db, "sessions"); n != len(devSessionTokens) {
		t.Errorf("after two writes there are %d sessions, want %d", n, len(devSessionTokens))
	}
}

// The seeded Label is published, says the data is a fixture, and has the
// listed steward that publishing requires (docs/adr/023).
func TestSeedWritesAPublishedFixtureLabel(t *testing.T) {
	db, dataDir := freshSeedDB(t)
	s := newSeeder(db, dataDir, artsProfile())
	s.seedUsers()

	if err := seedLabel(db); err != nil {
		t.Fatalf("seedLabel: %v", err)
	}
	// Twice, as a re-seed would: still one row, one steward.
	if err := seedLabel(db); err != nil {
		t.Fatalf("seedLabel again: %v", err)
	}

	var prose string
	var published int
	if err := db.QueryRow(`SELECT prose, published FROM label WHERE id = 1`).Scan(&prose, &published); err != nil {
		t.Fatalf("read label: %v", err)
	}
	if published != 1 {
		t.Error("the seeded Label is not published, so a visitor never sees that the quilt is a fixture")
	}
	for _, want := range []string{"seed data", "invented", "Only the geography is real", "github.com/nathanswavely/patchwork"} {
		if !strings.Contains(prose, want) {
			t.Errorf("Label prose lacks %q:\n%s", want, prose)
		}
	}

	var listed int
	if err := db.QueryRow(`SELECT COUNT(*) FROM label_stewards s JOIN users u ON u.id = s.user_id
		WHERE s.listed = 1 AND u.email = ?`, seedStewardEmail).Scan(&listed); err != nil {
		t.Fatalf("count stewards: %v", err)
	}
	if listed != 1 || countRows(t, db, "label_stewards") != 1 {
		t.Errorf("want exactly one listed steward (%s), got %d of %d", seedStewardEmail, listed, countRows(t, db, "label_stewards"))
	}
}

func freshSeedDB(t *testing.T) (*database.DB, string) {
	t.Helper()
	dataDir := t.TempDir()
	migrations, err := fs.Sub(patchwork.MigrationsFS, "migrations")
	if err != nil {
		t.Fatalf("migrations fs: %v", err)
	}
	db, err := database.Open(filepath.Join(dataDir, "patchwork.db"), migrations)
	if err != nil {
		t.Fatalf("open database: %v", err)
	}
	t.Cleanup(func() { _ = db.Close() })
	ap.SetDomain("localhost")
	governance.SetDataDir(dataDir)
	if err := governance.InitInstanceRepo(dataDir); err != nil {
		t.Fatalf("init instance repo: %v", err)
	}
	return db, dataDir
}

func readFile(t *testing.T, path string) string {
	t.Helper()
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read %s: %v", path, err)
	}
	return strings.ReplaceAll(string(b), "\r\n", "\n")
}

func countRows(t *testing.T, db *database.DB, table string) int {
	t.Helper()
	var n int
	if err := db.QueryRow("SELECT COUNT(*) FROM " + table).Scan(&n); err != nil {
		t.Fatalf("count %s: %v", table, err)
	}
	return n
}
