package patchwork

import (
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

// A citation of docs/adr/<something> is the only link from a rule in code to
// its reason, and nothing checked that it led anywhere. A typo, or a range
// written as one token, reads as a pointer and resolves to nothing, so the
// next person to ask "why is it like this" finds a dead end exactly where the
// reason was supposed to be. This walks the source and requires every
// citation to name a record that exists.
//
// docs/adr itself is skipped: the records cite each other in prose, and some
// cite documents that live outside this repository. migrations/ is skipped
// because a merged migration is never edited, so a citation there that has
// gone wrong cannot be put right and the test would only ever be noise.

var adrCitation = regexp.MustCompile(`docs/adr/([A-Za-z0-9._-]*)`)

func TestEveryADRCitationResolves(t *testing.T) {
	var legacy = map[string]bool{}
	var dated []string
	for _, name := range dirEntries(t, "docs/adr", ".md") {
		if name == "README.md" {
			continue
		}
		stem := strings.TrimSuffix(name, ".md")
		if len(stem) >= 3 && isDigits(stem[:3]) && !(len(stem) > 3 && stem[3] != '-') {
			legacy[stem[:3]] = true
		}
		dated = append(dated, stem)
	}

	skipDirs := map[string]bool{".git": true, "node_modules": true, "copy": true, "release-notes": true}
	exts := map[string]bool{".go": true, ".js": true, ".svelte": true, ".sql": true, ".md": true,
		".yaml": true, ".yml": true, ".sh": true}

	err := filepath.WalkDir(".", func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		slash := filepath.ToSlash(path)
		if d.IsDir() {
			if skipDirs[d.Name()] || slash == "web/dist" || slash == "web/src/vendor" || slash == "docs/adr" || slash == "migrations" {
				return filepath.SkipDir
			}
			return nil
		}
		if !exts[filepath.Ext(path)] && d.Name() != "Makefile" {
			return nil
		}
		body, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		for i, line := range strings.Split(string(body), "\n") {
			for _, m := range adrCitation.FindAllStringSubmatch(line, -1) {
				token := strings.TrimRight(m[1], ".,;:)-_")
				token = strings.TrimSuffix(token, ".md")
				if !citationResolves(token, legacy, dated) {
					t.Errorf("%s:%d: docs/adr/%s does not resolve to a record", slash, i+1, token)
				}
			}
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}

func citationResolves(token string, legacy map[string]bool, dated []string) bool {
	if token == "" || token[0] < '0' || token[0] > '9' {
		return true // a generic mention (README, the directory), not a citation
	}
	if len(token) >= 10 && token[4] == '-' && token[7] == '-' && isDigits(token[:4]+token[5:7]+token[8:10]) {
		for _, stem := range dated {
			if strings.HasPrefix(stem, token) {
				return true
			}
		}
		return false
	}
	// NNN, or NNN-slug (a file name cited whole). NNN-NNN is a range, which
	// names one record and hides the other, so it is refused.
	if len(token) >= 3 && isDigits(token[:3]) &&
		(len(token) == 3 || (token[3] == '-' && len(token) > 4 && !isDigits(token[4:5]))) {
		return legacy[token[:3]]
	}
	if strings.HasPrefix(token, "0NN") {
		return true // the placeholder the docs use for "a legacy number"
	}
	return false
}

func isDigits(s string) bool {
	for _, r := range s {
		if r < '0' || r > '9' {
			return false
		}
	}
	return s != ""
}
