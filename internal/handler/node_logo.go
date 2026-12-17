package handler

import (
	"database/sql"
	"encoding/base64"
	"encoding/json"
	"net/http"
	"strconv"

	"github.com/patchwork-toolkit/patchwork/internal/auth"
	"github.com/patchwork-toolkit/patchwork/internal/clock"
	"github.com/patchwork-toolkit/patchwork/internal/database"
	"github.com/patchwork-toolkit/patchwork/internal/middleware"
	"github.com/patchwork-toolkit/patchwork/internal/model"
)

// A patch may wear its logo
// (docs/adr/2026-12-17-a-patch-may-wear-its-logo.md).
//
// The logo is a layer the quilt lays over a patch, never part of its block:
// the block stays fabric and seams (docs/adr/029), and the logo is drawn
// once on the patch page and once on the tile. It is the one image whose
// bytes the instance keeps (docs/adr/007 holds for every other), so it is
// held to a size that makes keeping it cheap, and it is shown to nobody
// outside the patch's admins until an instance admin has approved it.

const (
	logoPending  = "pending"
	logoApproved = "approved"
)

// validLogoPrint says whether a print colour is one the tile can wear:
// white, black, or a slot of the patch's bundle.
func validLogoPrint(s string) bool {
	switch s {
	case "white", "black", "0", "1", "2", "3", "4", "5":
		return true
	}
	return false
}

func logoURL(slug, version string) string {
	return "/api/v1/nodes/" + slug + "/logo?v=" + version
}

// nodeLogoFor is the logo a reader is shown on one patch: an approved one to
// anybody, a pending one only where showPending says so. Nil for none.
func nodeLogoFor(db *database.DB, nodeID, slug string, showPending bool) *model.NodeLogo {
	var l model.NodeLogo
	var version string
	err := db.QueryRow(
		"SELECT version, print_in, status FROM node_logos WHERE node_id = ?", nodeID,
	).Scan(&version, &l.Print, &l.Status)
	if err != nil || (l.Status != logoApproved && !showPending) {
		return nil
	}
	l.URL = logoURL(slug, version)
	return &l
}

// approvedLogos is every approved logo by patch id, for the tree: the quilt
// draws them all, and one query is cheaper than one a tile.
func approvedLogos(db *database.DB) map[string]*model.NodeLogo {
	out := map[string]*model.NodeLogo{}
	rows, err := db.Query(
		`SELECT l.node_id, n.slug, l.version, l.print_in
		   FROM node_logos l JOIN nodes n ON n.id = l.node_id
		  WHERE l.status = ?`, logoApproved)
	if err != nil {
		return out
	}
	defer rows.Close()
	for rows.Next() {
		var nodeID, slug, version, print string
		if err := rows.Scan(&nodeID, &slug, &version, &print); err != nil {
			continue
		}
		out[nodeID] = &model.NodeLogo{URL: logoURL(slug, version), Print: print, Status: logoApproved}
	}
	return out
}

// logoPatch resolves the patch a logo write is about and refuses anyone but
// its own admins. An instance admin holding no role there is refused like
// any other outsider: a logo says who a patch is, which is the patch's to
// say. It answers false after writing the refusal.
func logoPatch(db *database.DB, w http.ResponseWriter, r *http.Request) (nodeID, status string, ok bool) {
	user := middleware.UserFromContext(r.Context())
	slug := r.PathValue("slug")
	if err := db.QueryRow(
		"SELECT id, status FROM nodes WHERE slug = ? AND removed_at IS NULL", slug,
	).Scan(&nodeID, &status); err != nil {
		http.Error(w, `{"error":"patch not found"}`, http.StatusNotFound)
		return "", "", false
	}
	if user == nil || !userHasNodeRole(db, user.ID, nodeID, "admin") {
		http.Error(w, `{"error":"only this patch's admins can change its logo"}`, http.StatusForbidden)
		return "", "", false
	}
	return nodeID, status, true
}

// SetNodeLogo handles PUT /api/v1/nodes/{slug}/logo.
//
// The body is `{"png": "<base64>", "print": "white"}`. Sending `png` stores
// a new logo and puts it back in front of an instance admin, whatever the
// state of the one it replaces. Sending `print` alone changes only the
// colour the tile prints in, which is not a new picture and is not reviewed
// again.
func SetNodeLogo(db *database.DB) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		user := middleware.UserFromContext(r.Context())
		nodeID, status, ok := logoPatch(db, w, r)
		if !ok {
			return
		}
		// Nobody runs an unclaimed patch, so nobody there can say what its
		// logo is; a held or archived one is not on the quilt.
		if status != "active" {
			http.Error(w, `{"error":"only an active patch can have a logo"}`, http.StatusConflict)
			return
		}

		var req struct {
			PNG   *string `json:"png"`
			Print *string `json:"print"`
		}
		// Base64 is a third larger than the bytes it carries.
		body := http.MaxBytesReader(w, r.Body, logoMaxUpload*4/3+1024)
		if err := json.NewDecoder(body).Decode(&req); err != nil {
			http.Error(w, `{"error":"that file is too large for a logo"}`, http.StatusBadRequest)
			return
		}
		if req.PNG == nil && req.Print == nil {
			http.Error(w, `{"error":"send png, print, or both"}`, http.StatusBadRequest)
			return
		}
		if req.Print != nil && !validLogoPrint(*req.Print) {
			http.Error(w, `{"error":"print is white, black, or a fabric of the bundle (0 to 5)"}`, http.StatusBadRequest)
			return
		}

		if req.PNG == nil {
			res, err := db.Exec("UPDATE node_logos SET print_in = ? WHERE node_id = ?", *req.Print, nodeID)
			if err != nil {
				http.Error(w, `{"error":"failed to save the logo"}`, http.StatusInternalServerError)
				return
			}
			if n, _ := res.RowsAffected(); n == 0 {
				http.Error(w, `{"error":"this patch has no logo"}`, http.StatusNotFound)
				return
			}
			writeLogo(db, w, nodeID, r.PathValue("slug"))
			return
		}

		raw, err := base64.StdEncoding.DecodeString(*req.PNG)
		if err != nil {
			http.Error(w, `{"error":"a logo has to be a PNG image"}`, http.StatusBadRequest)
			return
		}
		logo, mask, refusal := normalizeLogo(raw)
		if refusal != "" {
			writeJSONError(w, http.StatusBadRequest, refusal)
			return
		}

		print := "white"
		if req.Print != nil {
			print = *req.Print
		} else {
			// A replaced logo keeps the colour its tile already prints in.
			var kept string
			if db.QueryRow("SELECT print_in FROM node_logos WHERE node_id = ?", nodeID).Scan(&kept) == nil {
				print = kept
			}
		}

		version := logoVersion(logo)
		if _, err := db.Exec(
			`INSERT INTO node_logos (node_id, png, print_mask, version, print_in, status, created_at)
			 VALUES (?, ?, ?, ?, ?, ?, ?)
			 ON CONFLICT(node_id) DO UPDATE SET
			   png = excluded.png, print_mask = excluded.print_mask, version = excluded.version,
			   print_in = excluded.print_in, status = excluded.status, created_at = excluded.created_at,
			   decided_at = NULL, decided_by = NULL`,
			nodeID, logo, mask, version, print, logoPending, clock.Now(),
		); err != nil {
			http.Error(w, `{"error":"failed to save the logo"}`, http.StatusInternalServerError)
			return
		}
		auth.LogAuditEventJSON(db, user.ID, "node.logo_set", "node", nodeID,
			map[string]any{"bytes": len(logo), "version": version}, clientIP(r))
		writeLogo(db, w, nodeID, r.PathValue("slug"))
	}
}

func writeLogo(db *database.DB, w http.ResponseWriter, nodeID, slug string) {
	w.Header().Set("Content-Type", "application/json")
	if err := json.NewEncoder(w).Encode(map[string]any{"logo": nodeLogoFor(db, nodeID, slug, true)}); err != nil {
		return
	}
}

// DeleteNodeLogo handles DELETE /api/v1/nodes/{slug}/logo. The bytes go with
// the row; nothing of a removed logo is kept.
func DeleteNodeLogo(db *database.DB) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		user := middleware.UserFromContext(r.Context())
		nodeID, _, ok := logoPatch(db, w, r)
		if !ok {
			return
		}
		res, err := db.Exec("DELETE FROM node_logos WHERE node_id = ?", nodeID)
		if err != nil {
			http.Error(w, `{"error":"failed to remove the logo"}`, http.StatusInternalServerError)
			return
		}
		if n, _ := res.RowsAffected(); n > 0 {
			auth.LogAuditEventJSON(db, user.ID, "node.logo_removed", "node", nodeID, nil, clientIP(r))
		}
		w.Header().Set("Content-Type", "application/json")
		if _, err := w.Write([]byte(`{"logo":null}`)); err != nil {
			return
		}
	}
}

// GetNodeLogo handles GET /api/v1/nodes/{slug}/logo: the image itself.
//
// `?print=rrggbb` answers the one-colour print in that colour instead of
// the logo. An approved logo is public and, because its version is in its
// address, cached for good. A pending one is served only to the patch's own
// admins; to anyone else it is the same 404 a patch with no logo gives. An
// instance admin reviewing one reads it at the queue's own address
// (GetPendingLogoImage), so this route asks nobody whether they run the
// quilt (docs/adr/115).
func GetNodeLogo(db *database.DB) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		viewer := viewerOf(r)
		var nodeID, status, version string
		var logo, mask []byte
		err := db.QueryRow(
			`SELECT n.id, l.status, l.version, l.png, l.print_mask
			   FROM node_logos l JOIN nodes n ON n.id = l.node_id
			  WHERE n.slug = ? AND n.removed_at IS NULL AND n.status = 'active'`, r.PathValue("slug"),
		).Scan(&nodeID, &status, &version, &logo, &mask)
		if err != nil {
			http.NotFound(w, r)
			return
		}
		if status != logoApproved && (viewer == nil || !userHasNodeRole(db, viewer.ID, nodeID, "admin")) {
			http.NotFound(w, r)
			return
		}
		writeLogoImage(w, r, logo, mask, status == logoApproved && r.URL.Query().Get("v") == version)
	}
}

// GetPendingLogoImage handles GET /api/v1/admin/logos/{nodeId}/image: a logo
// as the instance admin reviewing it has to see it, whatever its state.
// Never cached.
func GetPendingLogoImage(db *database.DB) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		var logo, mask []byte
		if err := db.QueryRow(
			"SELECT png, print_mask FROM node_logos WHERE node_id = ?", r.PathValue("nodeId"),
		).Scan(&logo, &mask); err != nil {
			http.NotFound(w, r)
			return
		}
		writeLogoImage(w, r, logo, mask, false)
	}
}

// writeLogoImage answers a logo, or its print where the request asks for
// one, as a PNG. `forGood` is whether the answer may be cached for good.
func writeLogoImage(w http.ResponseWriter, r *http.Request, logo, mask []byte, forGood bool) {
	out := logo
	if p := r.URL.Query().Get("print"); p != "" {
		c, ok := parseHexColor(p)
		if !ok {
			http.Error(w, "print is six hex digits", http.StatusBadRequest)
			return
		}
		tinted, err := tintLogoPrint(mask, c)
		if err != nil {
			http.Error(w, "failed to draw the print", http.StatusInternalServerError)
			return
		}
		out = tinted
	}

	h := w.Header()
	h.Set("Content-Type", "image/png")
	h.Set("X-Content-Type-Options", "nosniff")
	h.Set("Content-Length", strconv.Itoa(len(out)))
	if forGood {
		h.Set("Cache-Control", "public, max-age=31536000, immutable")
	} else {
		h.Set("Cache-Control", "private, no-store")
	}
	if _, err := w.Write(out); err != nil {
		return
	}
}

type logoQueueItem struct {
	NodeID    string `json:"node_id"`
	Slug      string `json:"slug"`
	Name      string `json:"name"`
	URL       string `json:"url"`
	Bytes     int    `json:"bytes"`
	CreatedAt string `json:"created_at"`
}

// ListPendingLogos handles GET /api/v1/admin/logos: the logos waiting on an
// instance admin, oldest first. Unpaged: it is a queue of at most one row a
// patch, and it empties as it is worked.
func ListPendingLogos(db *database.DB) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		rows, err := db.Query(
			`SELECT n.id, n.slug, n.name, l.version, LENGTH(l.png), l.created_at
			   FROM node_logos l JOIN nodes n ON n.id = l.node_id
			  WHERE l.status = ? AND n.removed_at IS NULL AND n.status = 'active'
			  ORDER BY l.created_at ASC`, logoPending)
		if err != nil {
			http.Error(w, `{"error":"failed to list logos"}`, http.StatusInternalServerError)
			return
		}
		defer rows.Close()
		out := []logoQueueItem{}
		for rows.Next() {
			var it logoQueueItem
			var version string
			if err := rows.Scan(&it.NodeID, &it.Slug, &it.Name, &version, &it.Bytes, &it.CreatedAt); err != nil {
				continue
			}
			it.URL = "/api/v1/admin/logos/" + it.NodeID + "/image?v=" + version
			out = append(out, it)
		}
		w.Header().Set("Content-Type", "application/json")
		if err := json.NewEncoder(w).Encode(map[string]any{"items": out}); err != nil {
			return
		}
	}
}

// DecideLogo handles PATCH /api/v1/admin/logos/{nodeId}.
//
// `approve` publishes a pending logo. `remove` deletes one in any state,
// which is both how a pending logo is declined and how an approved one is
// taken down after a report: the patch is left alone and wears its block
// and motif, the way `reset_appearance` and `remove_image` leave it.
func DecideLogo(db *database.DB) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		user := middleware.UserFromContext(r.Context())
		nodeID := r.PathValue("nodeId")
		var req struct {
			Action string `json:"action"`
		}
		if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4<<10)).Decode(&req); err != nil {
			http.Error(w, `{"error":"invalid request body"}`, http.StatusBadRequest)
			return
		}

		var status string
		if err := db.QueryRow("SELECT status FROM node_logos WHERE node_id = ?", nodeID).Scan(&status); err != nil {
			if err == sql.ErrNoRows {
				http.Error(w, `{"error":"that patch has no logo"}`, http.StatusNotFound)
				return
			}
			http.Error(w, `{"error":"failed to read the logo"}`, http.StatusInternalServerError)
			return
		}

		switch req.Action {
		case "approve":
			if status != logoPending {
				http.Error(w, `{"error":"that logo is not waiting for review"}`, http.StatusConflict)
				return
			}
			if _, err := db.Exec(
				"UPDATE node_logos SET status = ?, decided_at = ?, decided_by = ? WHERE node_id = ? AND status = ?",
				logoApproved, clock.Now(), user.ID, nodeID, logoPending,
			); err != nil {
				http.Error(w, `{"error":"failed to approve the logo"}`, http.StatusInternalServerError)
				return
			}
			auth.LogAuditEventJSON(db, user.ID, "admin.logo_approved", "node", nodeID, nil, clientIP(r))
		case "remove":
			if _, err := db.Exec("DELETE FROM node_logos WHERE node_id = ?", nodeID); err != nil {
				http.Error(w, `{"error":"failed to remove the logo"}`, http.StatusInternalServerError)
				return
			}
			auth.LogAuditEventJSON(db, user.ID, "admin.logo_removed", "node", nodeID,
				map[string]any{"was": status}, clientIP(r))
		default:
			http.Error(w, `{"error":"action is approve or remove"}`, http.StatusBadRequest)
			return
		}

		w.Header().Set("Content-Type", "application/json")
		if _, err := w.Write([]byte(`{"status":"ok"}`)); err != nil {
			return
		}
	}
}
