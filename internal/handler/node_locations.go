package handler

import (
	"encoding/json"
	"fmt"
	"log"
	"net/http"
	"strings"
	"time"

	"github.com/patchwork-toolkit/patchwork/internal/auth"
	"github.com/patchwork-toolkit/patchwork/internal/database"
	"github.com/patchwork-toolkit/patchwork/internal/middleware"
	"github.com/patchwork-toolkit/patchwork/internal/model"
)

// A patch may be in more than one place
// (docs/adr/2026-12-12-a-patch-may-be-in-more-than-one-place.md), and no
// location is the main one
// (docs/adr/2026-12-12-no-location-is-the-main-one.md): they are one list
// of equals in the order the patch's admins keep. Where they are stored is
// not part of that. The first in the order lives on the patch itself
// (nodes.location_label, address, latitude, longitude), which is where
// every reader older than the list looks, and each later one is a row in
// node_locations. Each keeps ADR 082's rule: the address is prose, the
// marker is a placed point, and naming one never sets the other.
const (
	// A handful of venues, not a directory of them.
	maxLocations = 10
	// A label is what the place is called beside the address.
	maxLocationLabel   = 60
	maxLocationAddress = 200
)

// validateCoordinate checks a latitude or longitude value taken from a JSON
// request. A nil value is an explicit null — clearing the position — and is
// always allowed; a present value must be a number within its geographic
// range (lat −90..90, lng −180..180). Placement is map-drag only, so the
// numbers a client can send are already bounded, but a stored out-of-range
// coordinate would put a marker nowhere or throw off the map's fit, so it is
// rejected rather than clamped.
func validateCoordinate(field string, val interface{}) (interface{}, error) {
	if val == nil {
		return nil, nil
	}
	f, ok := val.(float64)
	if !ok {
		return nil, fmt.Errorf("%s must be a number or null", field)
	}
	switch field {
	case "latitude":
		if f < -90 || f > 90 {
			return nil, fmt.Errorf("latitude must be between -90 and 90")
		}
	case "longitude":
		if f < -180 || f > 180 {
			return nil, fmt.Errorf("longitude must be between -180 and 180")
		}
	}
	return f, nil
}

// locationsOf returns a patch's locations in the order its admins keep
// them: the one stored on the patch first, when it has an address or a
// marker, then its node_locations rows. The first carries no id, because
// it is not a row. Always a slice, so the payload says "none" with an
// empty array and never with an absent key.
func locationsOf(db *database.DB, nodeID string) []model.NodeLocation {
	out := []model.NodeLocation{}
	var first model.NodeLocation
	if err := db.QueryRow(
		`SELECT location_label, address, latitude, longitude FROM nodes WHERE id = ?`, nodeID,
	).Scan(&first.Label, &first.Address, &first.Latitude, &first.Longitude); err != nil {
		log.Printf("locations of %s: %v", nodeID, err)
		return out
	}
	if first.Address != "" || first.Latitude != nil {
		out = append(out, first)
	}
	return append(out, locationRowsOf(db, nodeID)...)
}

// locationRowsOf returns a patch's node_locations rows in order: every
// location but the first.
func locationRowsOf(db *database.DB, nodeID string) []model.NodeLocation {
	out := []model.NodeLocation{}
	rows, err := db.Query(
		`SELECT id, label, address, latitude, longitude FROM node_locations
		 WHERE node_id = ? ORDER BY position, id`, nodeID)
	if err != nil {
		log.Printf("locations of %s: %v", nodeID, err)
		return out
	}
	defer rows.Close()
	for rows.Next() {
		var l model.NodeLocation
		if err := rows.Scan(&l.ID, &l.Label, &l.Address, &l.Latitude, &l.Longitude); err != nil {
			log.Printf("locations of %s: %v", nodeID, err)
			continue
		}
		out = append(out, l)
	}
	return out
}

// allLocations returns every patch's locations, keyed by patch id, for a
// read that lists many patches at once. The caller attaches them only to
// the rows its own query already decided to hand over, so this widens
// nobody's view of a private patch.
func allLocations(db *database.DB) map[string][]model.NodeLocation {
	out := map[string][]model.NodeLocation{}
	rows, err := db.Query(
		`SELECT id AS node_id, '' AS id, location_label AS label, address, latitude, longitude, -1 AS position
		   FROM nodes WHERE address != '' OR latitude IS NOT NULL
		 UNION ALL
		 SELECT node_id, id, label, address, latitude, longitude, position FROM node_locations
		 ORDER BY node_id, position, id`)
	if err != nil {
		log.Printf("all locations: %v", err)
		return out
	}
	defer rows.Close()
	for rows.Next() {
		var nodeID string
		var position int
		var l model.NodeLocation
		if err := rows.Scan(&nodeID, &l.ID, &l.Label, &l.Address, &l.Latitude, &l.Longitude, &position); err != nil {
			log.Printf("all locations: %v", err)
			continue
		}
		out[nodeID] = append(out[nodeID], l)
	}
	return out
}

// locationInput is one entry of the PUT. An id names a row the patch
// already has; an entry without one is new, or was the first.
type locationInput struct {
	ID        string      `json:"id"`
	Label     string      `json:"label"`
	Address   string      `json:"address"`
	Latitude  interface{} `json:"latitude"`
	Longitude interface{} `json:"longitude"`
}

// cleanLocation returns the entry ready to store, or a message for a 400.
func cleanLocation(in locationInput) (model.NodeLocation, string) {
	out := model.NodeLocation{ID: strings.TrimSpace(in.ID)}
	label, err := cleanShownText(in.Label, "a location's name")
	if err != nil {
		return out, err.Error()
	}
	address, err := cleanShownText(in.Address, "a location's address")
	if err != nil {
		return out, err.Error()
	}
	if len([]rune(label)) > maxLocationLabel {
		return out, fmt.Sprintf("a location's name can be at most %d characters", maxLocationLabel)
	}
	if len([]rune(address)) > maxLocationAddress {
		return out, fmt.Sprintf("a location's address can be at most %d characters", maxLocationAddress)
	}
	out.Label, out.Address = label, address
	lat, err := validateCoordinate("latitude", in.Latitude)
	if err != nil {
		return out, err.Error()
	}
	lng, err := validateCoordinate("longitude", in.Longitude)
	if err != nil {
		return out, err.Error()
	}
	if (lat == nil) != (lng == nil) {
		return out, "a map location needs both latitude and longitude"
	}
	if lat != nil {
		la, lo := lat.(float64), lng.(float64)
		out.Latitude, out.Longitude = &la, &lo
	}
	if address == "" && lat == nil {
		return out, "a location needs an address or a map location"
	}
	return out, ""
}

// SetNodeLocations handles PUT /api/v1/nodes/{slug}/locations: the whole
// list of a patch's locations, in the order sent. The first entry is
// written onto the patch itself and the rest are rows: one carrying an id
// keeps its row, one without is added, and a row left out is removed. An
// empty list leaves the patch with no address and off the map.
//
// Moving a location to the top therefore ends its row, and its id with it:
// an id names a row, not a place. Nothing points at one yet.
//
// The patch's own admins only. An unclaimed patch has none, so it keeps the
// one location its listing was given, edited through the patch's PATCH,
// until somebody claims it, and an instance admin holding no role in the
// patch is refused like anyone else (docs/adr/115). A 403 rather than a
// 404: where a patch is, is public.
func SetNodeLocations(db *database.DB) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		user := middleware.UserFromContext(r.Context())
		nodeID := NodeIDFromSlug(db, r.PathValue("slug"))
		if nodeID == "" {
			http.Error(w, `{"error":"node not found"}`, http.StatusNotFound)
			return
		}
		if user == nil || !userHasNodeRole(db, user.ID, nodeID, "admin") {
			http.Error(w, `{"error":"insufficient permissions"}`, http.StatusForbidden)
			return
		}
		var req struct {
			Locations []locationInput `json:"locations"`
		}
		if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 64<<10)).Decode(&req); err != nil {
			http.Error(w, `{"error":"invalid request body"}`, http.StatusBadRequest)
			return
		}
		if len(req.Locations) > maxLocations {
			writeJSONError(w, http.StatusBadRequest,
				fmt.Sprintf("a patch can list at most %d locations", maxLocations))
			return
		}

		cleaned := make([]model.NodeLocation, 0, len(req.Locations))
		named := map[string]bool{}
		for _, in := range req.Locations {
			l, msg := cleanLocation(in)
			if msg != "" {
				writeJSONError(w, http.StatusBadRequest, msg)
				return
			}
			if l.ID != "" {
				if named[l.ID] {
					writeJSONError(w, http.StatusBadRequest, "that location is not one of this patch's")
					return
				}
				named[l.ID] = true
			}
			cleaned = append(cleaned, l)
		}
		// The first entry lives on the patch, so the row it came from, if
		// it had one, is not kept.
		var first model.NodeLocation
		rest := cleaned
		if len(cleaned) > 0 {
			first, rest = cleaned[0], cleaned[1:]
		}
		kept := map[string]bool{}
		for _, l := range rest {
			if l.ID != "" {
				kept[l.ID] = true
			}
		}

		now := time.Now().UTC().Format(time.RFC3339)
		tx, err := db.Begin()
		if err != nil {
			http.Error(w, `{"error":"failed to save"}`, http.StatusInternalServerError)
			return
		}
		defer func() { _ = tx.Rollback() }()
		fail := func(err error) {
			log.Printf("set locations for %s: %v", nodeID, err)
			http.Error(w, `{"error":"failed to save"}`, http.StatusInternalServerError)
		}

		// Load existing row IDs inside the transaction so concurrent PUTs
		// cannot miss newly inserted rows or push the patch past maxLocations.
		existing := map[string]bool{}
		rows, err := tx.Query("SELECT id FROM node_locations WHERE node_id = ?", nodeID)
		if err != nil {
			fail(err)
			return
		}
		for rows.Next() {
			var id string
			if err := rows.Scan(&id); err != nil {
				_ = rows.Close()
				fail(err)
				return
			}
			existing[id] = true
		}
		if err := rows.Err(); err != nil {
			_ = rows.Close()
			fail(err)
			return
		}
		_ = rows.Close()

		for _, l := range cleaned {
			// An id from another patch (or one concurrently deleted) is not
			// found here rather than moved here.
			if l.ID != "" && !existing[l.ID] {
				writeJSONError(w, http.StatusBadRequest, "that location is not one of this patch's")
				return
			}
		}
		if _, err := tx.Exec(
			`UPDATE nodes SET location_label = ?, address = ?, latitude = ?, longitude = ?, updated_at = ? WHERE id = ?`,
			first.Label, first.Address, first.Latitude, first.Longitude, now, nodeID); err != nil {
			fail(err)
			return
		}
		for id := range existing {
			if kept[id] {
				continue
			}
			if _, err := tx.Exec("DELETE FROM node_locations WHERE id = ? AND node_id = ?", id, nodeID); err != nil {
				fail(err)
				return
			}
		}
		for i, l := range rest {
			if l.ID != "" {
				_, err = tx.Exec(
					`UPDATE node_locations SET label = ?, address = ?, latitude = ?, longitude = ?,
					 position = ?, updated_at = ? WHERE id = ? AND node_id = ?`,
					l.Label, l.Address, l.Latitude, l.Longitude, i, now, l.ID, nodeID)
			} else {
				_, err = tx.Exec(
					`INSERT INTO node_locations (id, node_id, label, address, latitude, longitude, position, created_at, updated_at)
					 VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?)`,
					auth.NewUUIDv7(), nodeID, l.Label, l.Address, l.Latitude, l.Longitude, i, now, now)
			}
			if err != nil {
				fail(err)
				return
			}
		}
		if err := tx.Commit(); err != nil {
			fail(err)
			return
		}
		auth.LogAuditEventJSON(db, user.ID, "node.locations_set", "node", nodeID,
			map[string]any{"node_id": nodeID, "count": len(cleaned)}, clientIP(r))

		w.Header().Set("Content-Type", "application/json")
		if err := json.NewEncoder(w).Encode(map[string]interface{}{
			"locations": locationsOf(db, nodeID),
		}); err != nil {
			log.Printf("set locations for %s: encode: %v", nodeID, err)
		}
	}
}
