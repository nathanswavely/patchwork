package governance

import (
	"testing"
)

// A repo that never had a rules file runs on the defaults, as it always has.
// Only a failure to read, or a file that does not parse, is an error; the
// difference matters because the startup backfill reads every patch.
func TestReadRules_NoRulesFileMeansDefaults(t *testing.T) {
	dataDir := t.TempDir()
	nodeID := "no-rules-file"
	if err := initBareRepoWithFiles(NodeRepoPath(dataDir, nodeID), map[string]string{"charter.md": "# Charter\n"}, "init"); err != nil {
		t.Fatalf("init repo: %v", err)
	}
	rules, err := ReadRules(dataDir, nodeID)
	if err != nil {
		t.Fatalf("ReadRules on a repo with no rules file: %v", err)
	}
	if *rules != *DefaultRules() {
		t.Fatalf("got %+v, want the defaults", *rules)
	}
}
