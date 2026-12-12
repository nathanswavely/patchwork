package governance

import (
	"fmt"
	"log"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/go-git/go-git/v5"
	"github.com/go-git/go-git/v5/plumbing"
	"github.com/go-git/go-git/v5/plumbing/object"
)

// DirectEdit commits a change directly to the main branch.
// Used for admin edits that don't go through the proposal process.
func DirectEdit(dataDir, nodeID, filename, newContent, authorName, authorEmail, message string) (string, error) {
	repoPath := NodeRepoPath(dataDir, nodeID)

	// For bare repos, we need to manipulate objects directly.
	repo, err := openBare(repoPath)
	if err != nil {
		return "", fmt.Errorf("open repo: %w", err)
	}

	// Get current HEAD
	ref, err := repo.Head()
	if err != nil {
		// Empty repo — create first commit
		return createFirstCommit(repo, filename, newContent, authorName, authorEmail, message)
	}

	parentCommit, err := repo.CommitObject(ref.Hash())
	if err != nil {
		return "", fmt.Errorf("parent commit: %w", err)
	}

	parentTree, err := parentCommit.Tree()
	if err != nil {
		return "", fmt.Errorf("parent tree: %w", err)
	}

	// Create new blob
	blobHash, err := storeBlob(repo, newContent)
	if err != nil {
		return "", err
	}

	// Build new tree with the updated file
	newTree, err := updateTree(repo, parentTree, filename, blobHash)
	if err != nil {
		return "", err
	}

	// Create commit
	sig := &object.Signature{
		Name:  authorName,
		Email: authorEmail,
		When:  time.Now(),
	}
	commitHash, err := createCommit(repo, newTree, []*object.Commit{parentCommit}, message, sig)
	if err != nil {
		return "", err
	}

	// Update HEAD
	refName := ref.Name()
	newRef := plumbing.NewHashReference(refName, commitHash)
	if err := repo.Storer.SetReference(newRef); err != nil {
		return "", fmt.Errorf("update ref: %w", err)
	}

	return commitHash.String(), nil
}

// CreateBranch creates a new branch with proposed changes to a file.
// Returns the commit SHA of the new branch head.
func CreateBranch(dataDir, nodeID, branchName, filename, newContent, authorName, authorEmail, message string) (string, error) {
	repo, err := openBare(NodeRepoPath(dataDir, nodeID))
	if err != nil {
		return "", fmt.Errorf("open repo: %w", err)
	}

	// Get current HEAD
	ref, err := repo.Head()
	if err != nil {
		return "", fmt.Errorf("head: %w", err)
	}

	parentCommit, err := repo.CommitObject(ref.Hash())
	if err != nil {
		return "", fmt.Errorf("parent: %w", err)
	}

	parentTree, err := parentCommit.Tree()
	if err != nil {
		return "", fmt.Errorf("tree: %w", err)
	}

	// Create blob + updated tree
	blobHash, err := storeBlob(repo, newContent)
	if err != nil {
		return "", err
	}

	newTree, err := updateTree(repo, parentTree, filename, blobHash)
	if err != nil {
		return "", err
	}

	// Create commit on the branch
	sig := &object.Signature{
		Name:  authorName,
		Email: authorEmail,
		When:  time.Now(),
	}
	commitHash, err := createCommit(repo, newTree, []*object.Commit{parentCommit}, message, sig)
	if err != nil {
		return "", err
	}

	// Create branch reference
	branchRef := plumbing.NewHashReference(
		plumbing.NewBranchReferenceName(branchName),
		commitHash,
	)
	if err := repo.Storer.SetReference(branchRef); err != nil {
		return "", fmt.Errorf("create branch: %w", err)
	}

	return commitHash.String(), nil
}

// MergeBranch merges a branch into the main branch (fast-forward or merge commit).
// Returns the resulting commit SHA.
func MergeBranch(dataDir, nodeID, branchName, authorName, authorEmail string) (string, error) {
	repo, err := openBare(NodeRepoPath(dataDir, nodeID))
	if err != nil {
		return "", fmt.Errorf("open repo: %w", err)
	}

	// Get main branch HEAD
	mainRef, err := repo.Head()
	if err != nil {
		return "", fmt.Errorf("main head: %w", err)
	}
	mainCommit, err := repo.CommitObject(mainRef.Hash())
	if err != nil {
		return "", fmt.Errorf("main commit: %w", err)
	}

	// Get branch HEAD
	branchRefName := plumbing.NewBranchReferenceName(branchName)
	branchRef, err := repo.Reference(branchRefName, true)
	if err != nil {
		return "", fmt.Errorf("branch %s not found: %w", branchName, err)
	}
	branchCommit, err := repo.CommitObject(branchRef.Hash())
	if err != nil {
		return "", fmt.Errorf("branch commit: %w", err)
	}

	// Check if fast-forward is possible (main is ancestor of branch)
	isAncestor, err := mainCommit.IsAncestor(branchCommit)
	if err != nil {
		return "", fmt.Errorf("ancestor check: %w", err)
	}

	var resultHash plumbing.Hash

	if isAncestor {
		// Fast-forward: just move the main ref to the branch commit
		resultHash = branchRef.Hash()
	} else {
		// Create a merge commit using the branch's tree (branch wins)
		sig := &object.Signature{
			Name:  authorName,
			Email: authorEmail,
			When:  time.Now(),
		}
		msg := fmt.Sprintf("Merge amendment: %s", branchName)
		resultHash, err = createCommit(repo, branchCommit.TreeHash, []*object.Commit{mainCommit, branchCommit}, msg, sig)
		if err != nil {
			return "", err
		}
	}

	// Update main branch reference
	newRef := plumbing.NewHashReference(mainRef.Name(), resultHash)
	if err := repo.Storer.SetReference(newRef); err != nil {
		return "", fmt.Errorf("update main: %w", err)
	}

	// Delete the merged branch
	if err := repo.Storer.RemoveReference(branchRefName); err != nil {
		log.Printf("governance: remove merged branch %s: %v", branchRefName, err)
	}

	return resultHash.String(), nil
}

// DeleteBranch removes a branch reference.
func DeleteBranch(dataDir, nodeID, branchName string) error {
	repo, err := openBare(NodeRepoPath(dataDir, nodeID))
	if err != nil {
		return fmt.Errorf("open repo: %w", err)
	}

	branchRefName := plumbing.NewBranchReferenceName(branchName)
	return repo.Storer.RemoveReference(branchRefName)
}

// --- Internal helpers ---

func titleFromFilename(filename string) string {
	name := filepath.Base(filename)
	name = strings.TrimSuffix(name, filepath.Ext(name))
	name = strings.ReplaceAll(name, "-", " ")
	name = strings.ReplaceAll(name, "_", " ")
	// Title case
	words := strings.Fields(name)
	for i, w := range words {
		if len(w) > 0 {
			words[i] = strings.ToUpper(w[:1]) + w[1:]
		}
	}
	return strings.Join(words, " ")
}

func storeBlob(repo *git.Repository, content string) (plumbing.Hash, error) {
	obj := repo.Storer.NewEncodedObject()
	obj.SetType(plumbing.BlobObject)
	obj.SetSize(int64(len(content)))
	w, err := obj.Writer()
	if err != nil {
		return plumbing.ZeroHash, fmt.Errorf("blob writer: %w", err)
	}
	if _, err := w.Write([]byte(content)); err != nil {
		return plumbing.ZeroHash, fmt.Errorf("write blob: %w", err)
	}
	if err := w.Close(); err != nil {
		return plumbing.ZeroHash, fmt.Errorf("close blob: %w", err)
	}
	hash, err := repo.Storer.SetEncodedObject(obj)
	if err != nil {
		return plumbing.ZeroHash, fmt.Errorf("store blob: %w", err)
	}
	return hash, nil
}

func updateTree(repo *git.Repository, parentTree *object.Tree, filename string, blobHash plumbing.Hash) (plumbing.Hash, error) {
	// Build new tree entries from parent, replacing the target file
	var entries []object.TreeEntry
	found := false
	for _, entry := range parentTree.Entries {
		if entry.Name == filename {
			entries = append(entries, object.TreeEntry{
				Name: filename,
				Mode: 0100644,
				Hash: blobHash,
			})
			found = true
		} else {
			entries = append(entries, entry)
		}
	}
	if !found {
		entries = append(entries, object.TreeEntry{
			Name: filename,
			Mode: 0100644,
			Hash: blobHash,
		})
	}

	sort.Slice(entries, func(i, j int) bool {
		return entries[i].Name < entries[j].Name
	})

	// Encode tree object
	treeObj := repo.Storer.NewEncodedObject()
	treeObj.SetType(plumbing.TreeObject)
	newTree := &object.Tree{Entries: entries}
	err := newTree.Encode(treeObj)
	if err != nil {
		return plumbing.ZeroHash, fmt.Errorf("encode tree: %w", err)
	}
	treeHash, err := repo.Storer.SetEncodedObject(treeObj)
	if err != nil {
		return plumbing.ZeroHash, fmt.Errorf("store tree: %w", err)
	}
	return treeHash, nil
}

func createCommit(repo *git.Repository, treeHash plumbing.Hash, parents []*object.Commit, message string, sig *object.Signature) (plumbing.Hash, error) {
	commitObj := repo.Storer.NewEncodedObject()
	commitObj.SetType(plumbing.CommitObject)

	var parentHashes []plumbing.Hash
	for _, p := range parents {
		parentHashes = append(parentHashes, p.Hash)
	}

	commit := &object.Commit{
		Author:       *sig,
		Committer:    *sig,
		Message:      message,
		TreeHash:     treeHash,
		ParentHashes: parentHashes,
	}
	err := commit.Encode(commitObj)
	if err != nil {
		return plumbing.ZeroHash, fmt.Errorf("encode commit: %w", err)
	}
	hash, err := repo.Storer.SetEncodedObject(commitObj)
	if err != nil {
		return plumbing.ZeroHash, fmt.Errorf("store commit: %w", err)
	}
	return hash, nil
}

func createFirstCommit(repo *git.Repository, filename, content, authorName, authorEmail, message string) (string, error) {
	blobHash, err := storeBlob(repo, content)
	if err != nil {
		return "", err
	}

	entries := []object.TreeEntry{{
		Name: filename,
		Mode: 0100644,
		Hash: blobHash,
	}}

	treeObj := repo.Storer.NewEncodedObject()
	treeObj.SetType(plumbing.TreeObject)
	tree := &object.Tree{Entries: entries}
	if err := tree.Encode(treeObj); err != nil {
		return "", fmt.Errorf("encode tree: %w", err)
	}
	treeHash, err := repo.Storer.SetEncodedObject(treeObj)
	if err != nil {
		return "", fmt.Errorf("store tree: %w", err)
	}

	sig := &object.Signature{
		Name:  authorName,
		Email: authorEmail,
		When:  time.Now(),
	}
	commitHash, err := createCommit(repo, treeHash, nil, message, sig)
	if err != nil {
		return "", err
	}

	// Set HEAD → refs/heads/main
	mainRef := plumbing.NewHashReference(plumbing.NewBranchReferenceName("main"), commitHash)
	if err := repo.Storer.SetReference(mainRef); err != nil {
		return "", fmt.Errorf("set main ref: %w", err)
	}
	headRef := plumbing.NewSymbolicReference(plumbing.HEAD, plumbing.NewBranchReferenceName("main"))
	if err := repo.Storer.SetReference(headRef); err != nil {
		return "", fmt.Errorf("set HEAD: %w", err)
	}

	return commitHash.String(), nil
}
