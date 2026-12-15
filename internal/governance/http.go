package governance

import (
	"bytes"
	"compress/gzip"
	"fmt"
	"io"
	"log"
	"net/http"
	"strings"

	"github.com/go-git/go-git/v5/plumbing"
	"github.com/go-git/go-git/v5/plumbing/format/packfile"
	"github.com/go-git/go-git/v5/plumbing/protocol/packp"
	"github.com/go-git/go-git/v5/plumbing/revlist"
)

// GitHTTPHandler returns an HTTP handler that serves git smart HTTP protocol
// for governance repos. This allows `git clone` and `git fetch` over HTTP.
//
// Routes:
//   GET  /api/v1/nodes/{slug}/governance.git/info/refs?service=git-upload-pack
//   POST /api/v1/nodes/{slug}/governance.git/git-upload-pack
//
// What leaves here is the whole bare repository — every document body, its
// full revision history and its diffs — so this route takes the whole-shelf
// rule rather than the per-document one the REST layer applies (docs/adr/110).
// A repo cannot be filtered row by row the way a listing can.
//
// authorize answers "may this caller have all of it" and resolves the slug in
// the same breath, because both answers leave here as the same 404: a patch
// that does not exist and a patch this caller may not clone are one response,
// or the difference between them is an oracle for the existence of a private
// patch.
func GitHTTPHandler(authorize func(r *http.Request, slug string) string) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		// Extract the slug and git path from the URL.
		// Expected URL patterns:
		//   /api/v1/nodes/{slug}/governance.git/info/refs
		//   /api/v1/nodes/{slug}/governance.git/git-upload-pack
		path := r.URL.Path

		// Find the governance.git part
		idx := strings.Index(path, "/governance.git/")
		if idx < 0 {
			http.Error(w, "invalid path", http.StatusBadRequest)
			return
		}

		// Extract slug from the path before governance.git
		prefix := path[:idx]
		parts := strings.Split(strings.Trim(prefix, "/"), "/")
		if len(parts) < 1 {
			http.Error(w, "missing slug", http.StatusBadRequest)
			return
		}
		slug := parts[len(parts)-1]

		// Resolve the slug and ask whether this caller may have the repo.
		// "" is both refusals at once — see the note above.
		nodeID := authorize(r, slug)
		if nodeID == "" {
			http.Error(w, "patch not found", http.StatusNotFound)
			return
		}

		gitPath := path[idx+len("/governance.git"):]

		switch {
		case r.Method == "GET" && gitPath == "/info/refs":
			handleInfoRefs(w, r, nodeID)
		case r.Method == "POST" && gitPath == "/git-upload-pack":
			handleUploadPack(w, r, nodeID)
		default:
			http.Error(w, "not found", http.StatusNotFound)
		}
	})
}

// handleInfoRefs serves GET /info/refs?service=git-upload-pack
// Returns the list of refs (branches, tags) in the repo.
func handleInfoRefs(w http.ResponseWriter, r *http.Request, nodeID string) {
	service := r.URL.Query().Get("service")
	if service != "git-upload-pack" {
		http.Error(w, "only git-upload-pack is supported", http.StatusForbidden)
		return
	}

	dataDir := GetDataDir()
	if dataDir == "" {
		http.Error(w, "governance not configured", http.StatusInternalServerError)
		return
	}

	repo, err := openBare(NodeRepoPath(dataDir, nodeID))
	if err != nil {
		http.Error(w, "repository not found", http.StatusNotFound)
		return
	}

	// Collect refs
	refs, err := repo.References()
	if err != nil {
		http.Error(w, "failed to list refs", http.StatusInternalServerError)
		return
	}

	w.Header().Set("Content-Type", "application/x-git-upload-pack-advertisement")
	w.Header().Set("Cache-Control", "no-cache")

	// Write pktline header
	writePktLine(w, "# service=git-upload-pack\n")
	writePktFlush(w)

	// Write refs in pktline format
	first := true
	if err := refs.ForEach(func(ref *plumbing.Reference) error {
		if ref.Type() == plumbing.SymbolicReference {
			return nil // skip HEAD symbolic ref in listing
		}
		hash := ref.Hash().String()
		name := ref.Name().String()
		if first {
			// First line includes capabilities
			if _, err := fmt.Fprintf(w, "%04x%s %s\x00side-band-64k ofs-delta\n", len(hash)+1+len(name)+1+len("side-band-64k ofs-delta")+5, hash, name); err != nil {
				return err
			}
			first = false
		} else {
			writePktLine(w, fmt.Sprintf("%s %s\n", hash, name))
		}
		return nil
	}); err != nil {
		log.Printf("governance http: list refs for %s: %v", nodeID, err)
		return
	}

	// If empty repo (no refs), still need to send flush
	writePktFlush(w)
}

const (
	maxUploadPackCompressedBytes   = 2 << 20 // 2 MiB raw HTTP body
	maxUploadPackDecompressedBytes = 8 << 20 // 8 MiB decompressed upload-pack request
)

// handleUploadPack serves POST /git-upload-pack
// Receives a list of wants/haves and returns a packfile.
func handleUploadPack(w http.ResponseWriter, r *http.Request, nodeID string) {
	dataDir := GetDataDir()
	if dataDir == "" {
		http.Error(w, "governance not configured", http.StatusInternalServerError)
		return
	}

	repo, err := openBare(NodeRepoPath(dataDir, nodeID))
	if err != nil {
		http.Error(w, "repository not found", http.StatusNotFound)
		return
	}

	// Read the request body (may be gzip-encoded), bounded to stop oversized
	// payloads and gzip decompression bombs.
	rawBody, err := io.ReadAll(io.LimitReader(r.Body, maxUploadPackCompressedBytes+1))
	if err != nil {
		http.Error(w, "failed to read request", http.StatusBadRequest)
		return
	}
	if len(rawBody) > maxUploadPackCompressedBytes {
		http.Error(w, "request body too large", http.StatusRequestEntityTooLarge)
		return
	}

	var body io.Reader = bytes.NewReader(rawBody)
	if r.Header.Get("Content-Encoding") == "gzip" {
		gz, err := gzip.NewReader(bytes.NewReader(rawBody))
		if err != nil {
			http.Error(w, "bad gzip", http.StatusBadRequest)
			return
		}
		defer func() { _ = gz.Close() }()
		decompressed, err := io.ReadAll(io.LimitReader(gz, maxUploadPackDecompressedBytes+1))
		if err != nil {
			http.Error(w, "bad gzip", http.StatusBadRequest)
			return
		}
		if len(decompressed) > maxUploadPackDecompressedBytes {
			http.Error(w, "request body too large", http.StatusRequestEntityTooLarge)
			return
		}
		body = bytes.NewReader(decompressed)
	}

	// Parse upload-pack request
	upr := packp.NewUploadPackRequest()
	if err := upr.Decode(body); err != nil {
		http.Error(w, fmt.Sprintf("decode request: %v", err), http.StatusBadRequest)
		return
	}

	w.Header().Set("Content-Type", "application/x-git-upload-pack-result")
	w.Header().Set("Cache-Control", "no-cache")

	// Build the packfile
	storer := repo.Storer

	// Collect the objects needed
	haves := append([]plumbing.Hash(nil), upr.Haves...)

	wants := append([]plumbing.Hash(nil), upr.Wants...)

	if len(wants) == 0 {
		// Nothing wanted — send empty response
		writePktLine(w, "NAK\n")
		writePktFlush(w)
		return
	}

	// Get the objects to send
	objects, err := revlist.Objects(storer, wants, haves)
	if err != nil {
		http.Error(w, fmt.Sprintf("revlist: %v", err), http.StatusInternalServerError)
		return
	}

	// Write NAK (we don't do multi_ack)
	if _, err := io.WriteString(w, "0008NAK\n"); err != nil {
		log.Printf("governance http: write NAK: %v", err)
		return
	}

	// Encode packfile
	var packBuf bytes.Buffer
	enc := packfile.NewEncoder(&packBuf, storer, false)

	_, err = enc.Encode(objects, 0)
	if err != nil {
		// Response already started, can't send HTTP error
		return
	}

	if _, err := w.Write(packBuf.Bytes()); err != nil {
		log.Printf("governance http: write packfile: %v", err)
	}
}

// writePktLine writes a pkt-line formatted string.
func writePktLine(w io.Writer, data string) {
	if _, err := fmt.Fprintf(w, "%04x%s", len(data)+4, data); err != nil {
		log.Printf("governance http: write pkt-line: %v", err)
	}
}

// writePktFlush writes a pkt-line flush packet.
func writePktFlush(w io.Writer) {
	if _, err := fmt.Fprint(w, "0000"); err != nil {
		log.Printf("governance http: write pkt-flush: %v", err)
	}
}
