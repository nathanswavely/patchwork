package gazetteer

import (
	"database/sql"
	"fmt"
	"os"
	"strings"

	"github.com/patchwork-toolkit/patchwork/internal/clock"
)

// Builder writes a gazetteer file. It lives beside the reader so the two
// share one schema and one tokenizer; a builder that indexed text differently
// from the way the query folds it would produce a file that answers nothing,
// and no test of either half alone would notice.
type Builder struct {
	path    string
	tmpPath string
	db      *sql.DB
	tx      *sql.Tx
	place   *sql.Stmt
	token   *sql.Stmt
	nextID  int64
	written int
	skipped int
}

// NewBuilder creates a fresh build in a sibling .tmp file and leaves any
// existing file at path untouched until Finish atomically renames it into place.
func NewBuilder(path string) (*Builder, error) {
	tmpPath := path + ".tmp"
	if err := os.Remove(tmpPath); err != nil && !os.IsNotExist(err) {
		return nil, err
	}
	db, err := sql.Open("sqlite3", "file:"+tmpPath+"?_journal_mode=OFF&_synchronous=OFF")
	if err != nil {
		return nil, err
	}
	cleanup := func() {
		_ = db.Close()
		_ = os.Remove(tmpPath)
	}
	if _, err := db.Exec(Schema); err != nil {
		cleanup()
		return nil, err
	}
	tx, err := db.Begin()
	if err != nil {
		cleanup()
		return nil, err
	}
	b := &Builder{path: path, tmpPath: tmpPath, db: db, tx: tx, nextID: 1}
	if b.place, err = tx.Prepare(
		`INSERT INTO places (id, name, housenumber, street, city, postcode, lat, lon)
		 VALUES (?, ?, ?, ?, ?, ?, ?, ?)`); err != nil {
		b.Abort()
		return nil, err
	}
	if b.token, err = tx.Prepare(`INSERT INTO place_tokens (token, place_id) VALUES (?, ?)`); err != nil {
		b.Abort()
		return nil, err
	}
	return b, nil
}

// Add indexes one place. A place with nothing to match on is skipped rather
// than stored: a row with coordinates and no text can never be selected, and
// it would only inflate the file.
func (b *Builder) Add(p Place) error {
	tokens := PlaceTokens(p)
	if len(tokens) == 0 {
		b.skipped++
		return nil
	}
	id := b.nextID
	b.nextID++
	if _, err := b.place.Exec(id, p.Name, p.HouseNumber, p.Street, p.City, p.Postcode, p.Latitude, p.Longitude); err != nil {
		return err
	}
	for _, t := range tokens {
		if _, err := b.token.Exec(t, id); err != nil {
			return err
		}
	}
	b.written++
	return nil
}

// PlaceTokens is every token a place can be found by. Exported because the
// parity test asserts the builder indexes exactly what Tokenize would produce
// for the same text.
func PlaceTokens(p Place) []string {
	return Tokenize(strings.Join([]string{
		p.Name, p.HouseNumber, p.Street, p.City, p.Postcode,
	}, " "))
}

// Written and Skipped report what Add did, for the CLI's summary.
func (b *Builder) Written() int { return b.written }
func (b *Builder) Skipped() int { return b.skipped }

// Finish commits, indexes, closes, and atomically renames the sibling .tmp
// file into place. Indexes are built after the inserts: maintaining them across
// a county's worth of rows costs far more than one pass at the end.
func (b *Builder) Finish(source string, lat, lon, radiusKM float64) error {
	meta := map[string]string{
		"schema_version": fmt.Sprint(SchemaVersion),
		"built_at":       clock.Now(),
		"source":         source,
		"center_lat":     fmt.Sprintf("%.6f", lat),
		"center_lon":     fmt.Sprintf("%.6f", lon),
		"radius_km":      fmt.Sprintf("%g", radiusKM),
		"places":         fmt.Sprint(b.written),
	}
	for k, v := range meta {
		if _, err := b.tx.Exec(`INSERT INTO meta (key, value) VALUES (?, ?)`, k, v); err != nil {
			b.Abort()
			return err
		}
	}
	if err := b.tx.Commit(); err != nil {
		b.Abort()
		return err
	}
	b.tx = nil
	if _, err := b.db.Exec(SchemaIndexes); err != nil {
		b.Abort()
		return err
	}
	if _, err := b.db.Exec(`ANALYZE`); err != nil {
		b.Abort()
		return err
	}
	if _, err := b.db.Exec(`VACUUM`); err != nil {
		b.Abort()
		return err
	}
	err := b.db.Close()
	b.db = nil
	if err != nil {
		_ = os.Remove(b.tmpPath)
		return err
	}
	if err := os.Rename(b.tmpPath, b.path); err != nil {
		_ = os.Remove(b.tmpPath)
		return err
	}
	return nil
}

// Abort discards a partial build and removes the sibling .tmp file.
func (b *Builder) Abort() {
	if b.tx != nil {
		b.tx.Rollback()
		b.tx = nil
	}
	if b.db != nil {
		_ = b.db.Close()
		b.db = nil
	}
	if b.tmpPath != "" {
		_ = os.Remove(b.tmpPath)
	}
}
