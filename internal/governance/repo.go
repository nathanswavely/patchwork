// Package governance manages git-backed governance documents for Patchwork.
// Each patch gets a bare git repo. The instance has a base repo that patches fork from.
//
// All operations are performed via go-git (pure Go, no external git binary
// needed). This is a hard requirement: the production image is distroless and
// ships no git binary. In particular, never clone from a local filesystem path
// — go-git's file transport execs `git upload-pack` under the hood. Repos are
// created by writing git objects directly (see initBareRepoWithFiles); the
// gitless guarantee is enforced by TestGitlessRuntime.
package governance

import (
	"fmt"
	"log"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/go-git/go-git/v5"
	"github.com/go-git/go-git/v5/plumbing"
	"github.com/go-git/go-git/v5/plumbing/filemode"
	"github.com/go-git/go-git/v5/plumbing/object"
	"github.com/go-git/go-git/v5/plumbing/transport/client"
	githttp "github.com/go-git/go-git/v5/plumbing/transport/http"
)

// dataDir holds the base data directory (set at startup via SetDataDir).
var dataDir string

// SetDataDir stores the base data directory so governance functions can locate repos.
func SetDataDir(dir string) { dataDir = dir }

// GetDataDir returns the base data directory.
func GetDataDir() string { return dataDir }

func init() {
	// Register HTTP transport for go-git (needed for clone/fetch over HTTP)
	client.InstallProtocol("http", githttp.NewClient(nil))
	client.InstallProtocol("https", githttp.NewClient(nil))
}

// DocInfo describes a governance document (file) in a repo.
type DocInfo struct {
	Filename string `json:"filename"`
	Title    string `json:"title"` // derived from first heading or filename
	Size     int64  `json:"size"`
}

// CommitInfo describes a single commit in the governance repo history.
type CommitInfo struct {
	SHA           string    `json:"sha"`
	Message       string    `json:"message"`
	AuthorName    string    `json:"author_name"`
	AuthorEmail   string    `json:"author_email"`
	Date          time.Time `json:"date"`
	VersionNumber int       `json:"version_number"` // 1-indexed, computed from position in history
	// Repair marks a commit the repair pass wrote rather than a person:
	// "rebuilt" when it stands in for a repo's lost history, "restored" when
	// it brought one file back in line with the database, empty otherwise
	// (docs/adr/084). The history view reads this to say so out loud.
	Repair string `json:"repair,omitempty"`
	// AIUse is the edit's answer to whether AI made its text, read from the
	// commit's AI-Use trailer (docs/adr/2026-10-20-a-post-says-whether-ai-made-it.md).
	// Empty when the commit carries none: older edits, merges, repairs.
	AIUse string `json:"ai_use,omitempty"`
}

// aiUseTrailer is the git trailer a direct charter edit records its AI answer
// in. A trailer rather than a database column, because a charter's
// revisions already live in git and the answer belongs to the revision.
const aiUseTrailer = "AI-Use: "

// WithAIUseTrailer appends the AI-Use trailer to a commit message when the
// author answered. Unanswered leaves the message alone.
func WithAIUseTrailer(message string, aiUse *string) string {
	if aiUse == nil || *aiUse == "" {
		return message
	}
	return strings.TrimRight(message, "\n") + "\n\n" + aiUseTrailer + *aiUse
}

// splitAIUseTrailer separates the AI-Use trailer from a commit message, so
// the history view shows the message as written and the answer as a field.
func splitAIUseTrailer(message string) (string, string) {
	lines := strings.Split(message, "\n")
	for i := len(lines) - 1; i >= 0; i-- {
		line := strings.TrimSpace(lines[i])
		if line == "" {
			continue
		}
		if strings.HasPrefix(line, aiUseTrailer) {
			return strings.TrimSpace(strings.Join(lines[:i], "\n")), strings.TrimSpace(strings.TrimPrefix(line, aiUseTrailer))
		}
		break
	}
	return message, ""
}

// repoPath returns the filesystem path for a governance repo.
func repoPath(dataDir, repoID string) string {
	return filepath.Join(dataDir, "governance", repoID+".git")
}

// InstanceRepoPath returns the path to the instance-level governance repo.
func InstanceRepoPath(dataDir string) string {
	return repoPath(dataDir, "instance")
}

// NodeRepoPath returns the path to a node's governance repo.
func NodeRepoPath(dataDir, nodeID string) string {
	return repoPath(dataDir, nodeID)
}

// InitInstanceRepo creates the instance-level governance repo with default documents.
// If the repo already exists, this is a no-op.
func InitInstanceRepo(dataDir string) error {
	path := InstanceRepoPath(dataDir)
	if _, err := os.Stat(path); err == nil {
		return nil // already exists
	}

	if err := initBareRepoWithFiles(path, defaultInstanceFiles(), "Initial governance baseline"); err != nil {
		return fmt.Errorf("init instance repo: %w", err)
	}
	return nil
}

// ForkForNode creates a node's governance repo from the instance repo using a template.
// The template parameter selects which governance template to use (e.g., "casual", "collaborative").
// If template is empty, defaults to "casual". If the repo already exists, this is a no-op.
func ForkForNode(dataDir, nodeID, template string) error {
	nodePath := NodeRepoPath(dataDir, nodeID)
	if _, err := os.Stat(nodePath); err == nil {
		return nil // already exists
	}

	// Empty and unknown names fall back to casual, through the same helper
	// the creation handlers use to write the documents' rows, so the repo
	// and the database are made from one template.
	template = ResolveTemplate(template)

	// Build the node's files: community-standards.md (lining) + template
	// files: the rules, and each document at Filename(title) holding exactly
	// the body its governance_docs row gets (CreateTemplateDocs).
	files := map[string]string{
		Filename(DefaultLiningTitle): DefaultLiningBody,
	}
	for filename, content := range templateFiles(template) {
		files[filename] = content
	}

	msg := fmt.Sprintf("Initialize governance (%s template)", template)
	if err := initBareRepoWithFiles(nodePath, files, msg); err != nil {
		return fmt.Errorf("fork for node %s: %w", nodeID, err)
	}
	return nil
}

// initBareRepoWithFiles creates a bare repo at path whose main branch holds a
// single commit containing the given files (paths may be nested, e.g.
// "templates/casual/governance-rules.json"). The repo is built by writing git
// objects directly — no worktree, no clone, no git binary. On failure the
// half-created repo is removed so a retry starts clean.
func initBareRepoWithFiles(path string, files map[string]string, message string) error {
	return initBareRepoWithFilesAs(path, files, message, systemSignature())
}

// systemSignature is the identity ordinary Patchwork-authored commits wear.
func systemSignature() *object.Signature {
	return &object.Signature{
		Name:  "Patchwork System",
		Email: "system@patchwork.local",
		When:  time.Now(),
	}
}

// repairSignature is the identity the repair pass signs with, so a
// reconstructed commit is visibly not one somebody made (docs/adr/084).
func repairSignature() *object.Signature {
	return &object.Signature{
		Name:  RepairAuthorName,
		Email: RepairAuthorEmail,
		When:  time.Now(),
	}
}

// initBareRepoWithFilesAs is initBareRepoWithFiles with the commit's author
// spelled out.
func initBareRepoWithFilesAs(path string, files map[string]string, message string, sig *object.Signature) error {
	repo, err := git.PlainInit(path, true)
	if err != nil {
		return fmt.Errorf("init bare repo: %w", err)
	}

	fail := func(err error) error {
		if rmErr := os.RemoveAll(path); rmErr != nil {
			log.Printf("governance: remove half-built repo %s: %v", path, rmErr)
		}
		return err
	}

	treeHash, err := buildTreeFromFiles(repo, files)
	if err != nil {
		return fail(err)
	}

	commitHash, err := createCommit(repo, treeHash, nil, message, sig)
	if err != nil {
		return fail(err)
	}

	mainRef := plumbing.NewHashReference(plumbing.NewBranchReferenceName("main"), commitHash)
	if err := repo.Storer.SetReference(mainRef); err != nil {
		return fail(fmt.Errorf("set main ref: %w", err))
	}
	headRef := plumbing.NewSymbolicReference(plumbing.HEAD, plumbing.NewBranchReferenceName("main"))
	if err := repo.Storer.SetReference(headRef); err != nil {
		return fail(fmt.Errorf("set HEAD: %w", err))
	}
	return nil
}

// buildTreeFromFiles stores the files as blobs plus nested tree objects and
// returns the root tree hash. File paths use "/" separators.
func buildTreeFromFiles(repo *git.Repository, files map[string]string) (plumbing.Hash, error) {
	root := newTreeDir()
	for name, content := range files {
		blobHash, err := storeBlob(repo, content)
		if err != nil {
			return plumbing.ZeroHash, err
		}
		root.insert(strings.Split(name, "/"), blobHash)
	}
	return root.write(repo)
}

// treeDir is an in-memory directory used to assemble nested git trees.
type treeDir struct {
	blobs map[string]plumbing.Hash
	dirs  map[string]*treeDir
}

func newTreeDir() *treeDir {
	return &treeDir{blobs: map[string]plumbing.Hash{}, dirs: map[string]*treeDir{}}
}

func (d *treeDir) insert(parts []string, blobHash plumbing.Hash) {
	if len(parts) == 1 {
		d.blobs[parts[0]] = blobHash
		return
	}
	sub, ok := d.dirs[parts[0]]
	if !ok {
		sub = newTreeDir()
		d.dirs[parts[0]] = sub
	}
	sub.insert(parts[1:], blobHash)
}

// write encodes this directory (subdirectories first) as git tree objects and
// returns this directory's tree hash.
func (d *treeDir) write(repo *git.Repository) (plumbing.Hash, error) {
	var entries []object.TreeEntry
	for name, hash := range d.blobs {
		entries = append(entries, object.TreeEntry{Name: name, Mode: filemode.Regular, Hash: hash})
	}
	for name, sub := range d.dirs {
		hash, err := sub.write(repo)
		if err != nil {
			return plumbing.ZeroHash, err
		}
		entries = append(entries, object.TreeEntry{Name: name, Mode: filemode.Dir, Hash: hash})
	}

	// Git sorts tree entries as if directory names had a trailing "/".
	sort.Slice(entries, func(i, j int) bool {
		return treeSortKey(entries[i]) < treeSortKey(entries[j])
	})

	treeObj := repo.Storer.NewEncodedObject()
	treeObj.SetType(plumbing.TreeObject)
	if err := (&object.Tree{Entries: entries}).Encode(treeObj); err != nil {
		return plumbing.ZeroHash, fmt.Errorf("encode tree: %w", err)
	}
	hash, err := repo.Storer.SetEncodedObject(treeObj)
	if err != nil {
		return plumbing.ZeroHash, fmt.Errorf("store tree: %w", err)
	}
	return hash, nil
}

func treeSortKey(e object.TreeEntry) string {
	if e.Mode == filemode.Dir {
		return e.Name + "/"
	}
	return e.Name
}

// openBare opens a bare git repo.
func openBare(path string) (*git.Repository, error) {
	return git.PlainOpen(path)
}
