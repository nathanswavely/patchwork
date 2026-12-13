package governance

import (
	"fmt"
	"sort"
	"strings"

	"github.com/go-git/go-git/v5"
	"github.com/go-git/go-git/v5/plumbing"
	"github.com/go-git/go-git/v5/plumbing/object"
)

// ListDocuments returns all files in the main branch of a node's governance repo.
func ListDocuments(dataDir, nodeID string) ([]DocInfo, error) {
	repo, err := openBare(NodeRepoPath(dataDir, nodeID))
	if err != nil {
		return nil, fmt.Errorf("open repo: %w", err)
	}

	ref, err := repo.Head()
	if err != nil {
		return nil, nil // empty repo
	}

	commit, err := repo.CommitObject(ref.Hash())
	if err != nil {
		return nil, fmt.Errorf("head commit: %w", err)
	}

	tree, err := commit.Tree()
	if err != nil {
		return nil, fmt.Errorf("tree: %w", err)
	}

	var docs []DocInfo
	err = tree.Files().ForEach(func(f *object.File) error {
		// List .md files (governance documents) and governance-rules.json
		if strings.HasSuffix(f.Name, ".md") || f.Name == "governance-rules.json" {
			title := titleFromFilename(f.Name)
			docs = append(docs, DocInfo{
				Filename: f.Name,
				Title:    title,
				Size:     f.Size,
			})
		}
		return nil
	})
	if err != nil {
		return nil, fmt.Errorf("list files: %w", err)
	}

	sort.Slice(docs, func(i, j int) bool {
		return docs[i].Filename < docs[j].Filename
	})

	return docs, nil
}

// GetDocument returns the current content of a file from the main branch.
func GetDocument(dataDir, nodeID, filename string) (string, error) {
	repo, err := openBare(NodeRepoPath(dataDir, nodeID))
	if err != nil {
		return "", fmt.Errorf("open repo: %w", err)
	}

	ref, err := repo.Head()
	if err != nil {
		return "", fmt.Errorf("head: %w", err)
	}

	commit, err := repo.CommitObject(ref.Hash())
	if err != nil {
		return "", fmt.Errorf("commit: %w", err)
	}

	file, err := commit.File(filename)
	if err != nil {
		return "", fmt.Errorf("file %s not found: %w", filename, err)
	}

	content, err := file.Contents()
	if err != nil {
		return "", fmt.Errorf("read %s: %w", filename, err)
	}

	return content, nil
}

// GetDocumentAtVersion returns the content of a file at a specific commit SHA.
func GetDocumentAtVersion(dataDir, nodeID, filename, commitSHA string) (string, error) {
	repo, err := openBare(NodeRepoPath(dataDir, nodeID))
	if err != nil {
		return "", fmt.Errorf("open repo: %w", err)
	}

	hash := plumbing.NewHash(commitSHA)
	commit, err := repo.CommitObject(hash)
	if err != nil {
		return "", fmt.Errorf("commit %s: %w", commitSHA, err)
	}

	file, err := commit.File(filename)
	if err != nil {
		return "", fmt.Errorf("file %s at %s: %w", filename, commitSHA, err)
	}

	content, err := file.Contents()
	if err != nil {
		return "", fmt.Errorf("read: %w", err)
	}

	return content, nil
}

// GetDocumentBefore returns a file's content as it stood just before a
// commit: at its first parent. For the commit a merge produced that is the
// main branch the moment before the merge (MergeBranch puts main first, and a
// fast-forward lands the branch commit, whose only parent is main); for an
// amendment branch's commit it is main when the branch was cut. Either way it
// is the text the change was made against, which the live document stops
// being the moment the change applies.
//
// A file the parent does not have was created by the commit, so its prior
// content is empty rather than an error. A commit the repo does not hold
// (a repo rebuilt from rows, docs/adr/084) and a root commit are errors: no
// prior text can be said.
func GetDocumentBefore(dataDir, nodeID, filename, commitSHA string) (string, error) {
	repo, err := openBare(NodeRepoPath(dataDir, nodeID))
	if err != nil {
		return "", fmt.Errorf("open repo: %w", err)
	}

	commit, err := repo.CommitObject(plumbing.NewHash(commitSHA))
	if err != nil {
		return "", fmt.Errorf("commit %s: %w", commitSHA, err)
	}
	if commit.NumParents() == 0 {
		return "", fmt.Errorf("commit %s has no parent", commitSHA)
	}
	parent, err := commit.Parent(0)
	if err != nil {
		return "", fmt.Errorf("parent of %s: %w", commitSHA, err)
	}

	file, err := parent.File(filename)
	if err == object.ErrFileNotFound {
		return "", nil
	}
	if err != nil {
		return "", fmt.Errorf("file %s before %s: %w", filename, commitSHA, err)
	}
	return file.Contents()
}

// GetHistory returns the commit log for a specific file (most recent first).
func GetHistory(dataDir, nodeID, filename string) ([]CommitInfo, error) {
	repo, err := openBare(NodeRepoPath(dataDir, nodeID))
	if err != nil {
		return nil, fmt.Errorf("open repo: %w", err)
	}

	ref, err := repo.Head()
	if err != nil {
		return nil, nil // empty repo
	}

	logIter, err := repo.Log(&git.LogOptions{
		From:     ref.Hash(),
		FileName: &filename,
		Order:    git.LogOrderCommitterTime,
	})
	if err != nil {
		return nil, fmt.Errorf("log: %w", err)
	}
	defer logIter.Close()

	var history []CommitInfo
	err = logIter.ForEach(func(c *object.Commit) error {
		message, aiUse := splitAIUseTrailer(strings.TrimSpace(c.Message))
		history = append(history, CommitInfo{
			SHA:         c.Hash.String(),
			Message:     message,
			AIUse:       aiUse,
			AuthorName:  c.Author.Name,
			AuthorEmail: c.Author.Email,
			Date:        c.Author.When,
			Repair:      repairKind(c),
		})
		return nil
	})
	if err != nil {
		return nil, fmt.Errorf("walk log: %w", err)
	}

	// Number versions (oldest = 1)
	for i := range history {
		history[i].VersionNumber = len(history) - i
	}

	return history, nil
}
