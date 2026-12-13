package patchwork

import (
	"bytes"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"testing"
)

// A file that has outgrown a screen is a file nobody reads whole, and the
// size only ever moves one way unless something stops it. This test is a
// ratchet: every source file over fileSizeLimit lines is listed in
// filesize.ceilings with the number of lines it had, and that number may fall
// but never rise. A new file over the limit has no entry and fails.
//
// This test compares the tree with the list, so by itself it would pass a
// change that raised a number. scripts/ratchet-check.sh compares the list
// with main's copy in CI and is what refuses that.
//
// Set UPDATE_FILESIZE_CEILINGS=1 (make filesize-ceilings) to rewrite the
// ceilings from the tree. That is how a ceiling is lowered after a split.

const (
	fileSizeLimit    = 800
	ceilingsFilename = "filesize.ceilings"
)

const ceilingsHeader = `# Source files over 800 lines, and the most lines each may have.
#
# Entries are never added and numbers never raised by hand or by an agent.
# CI compares this file with main's and fails on either
# (scripts/ratchet-check.sh). A ceiling only moves down: after a split, run
# make filesize-ceilings, which is the one thing allowed to write it.
#
# Format: <lines><TAB><path>, forward slashes, sorted by path.
`

func TestNoSourceFileOutgrowsItsCeiling(t *testing.T) {
	actual := oversizedFiles(t)

	if os.Getenv("UPDATE_FILESIZE_CEILINGS") == "1" {
		var buf bytes.Buffer
		buf.WriteString(ceilingsHeader)
		for _, p := range sortedKeys(actual) {
			fmt.Fprintf(&buf, "%d\t%s\n", actual[p], p)
		}
		if err := os.WriteFile(ceilingsFilename, buf.Bytes(), 0o644); err != nil {
			t.Fatal(err)
		}
		return
	}

	ceilings := readCeilings(t)

	for _, p := range sortedKeys(actual) {
		n := actual[p]
		ceiling, listed := ceilings[p]
		switch {
		case !listed:
			t.Errorf("%s has %d lines, over the %d-line limit, and has no entry: new file over the limit, split it",
				p, n, fileSizeLimit)
		case n > ceiling:
			t.Errorf("%s has %d lines, over its ceiling of %d: grew past its ceiling, move code out, do not raise the number",
				p, n, ceiling)
		}
	}
	// A ceiling that is now higher than its file, or an entry for a file that
	// has come back under the limit, is slack and not a failure. Failing on it
	// would make two branches that each trim the same file conflict on one
	// line of the list, which is the ledger's problem over again. The slack
	// is taken up whenever somebody runs make filesize-ceilings.
}

func oversizedFiles(t *testing.T) map[string]int {
	t.Helper()
	out := map[string]int{}
	for _, root := range []string{"cmd", "internal", "web/src"} {
		err := filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
			if err != nil {
				if os.IsNotExist(err) {
					return nil
				}
				return err
			}
			slash := filepath.ToSlash(path)
			if d.IsDir() {
				switch d.Name() {
				case "node_modules", "e2e", "test":
					return filepath.SkipDir
				}
				if slash == "web/src/vendor" {
					return filepath.SkipDir
				}
				return nil
			}
			name := d.Name()
			switch filepath.Ext(name) {
			case ".go", ".svelte", ".js":
			default:
				return nil
			}
			if strings.HasSuffix(name, "_test.go") || strings.HasSuffix(name, ".test.js") || strings.HasSuffix(name, ".spec.js") {
				return nil
			}
			body, err := os.ReadFile(path)
			if err != nil {
				return err
			}
			if n := bytes.Count(body, []byte("\n")); n > fileSizeLimit {
				out[slash] = n
			}
			return nil
		})
		if err != nil {
			t.Fatal(err)
		}
	}
	return out
}

func readCeilings(t *testing.T) map[string]int {
	t.Helper()
	body, err := os.ReadFile(ceilingsFilename)
	if err != nil {
		t.Fatalf("%s: %v (UPDATE_FILESIZE_CEILINGS=1 writes it)", ceilingsFilename, err)
	}
	out := map[string]int{}
	for i, line := range strings.Split(string(body), "\n") {
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		num, path, ok := strings.Cut(line, "\t")
		n, err := strconv.Atoi(num)
		if !ok || err != nil {
			t.Fatalf("%s:%d: want <lines><TAB><path>, got %q", ceilingsFilename, i+1, line)
		}
		out[path] = n
	}
	return out
}

func sortedKeys(m map[string]int) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	return keys
}
