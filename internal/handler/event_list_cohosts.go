package handler

import (
	"strings"

	"github.com/patchwork-toolkit/patchwork/internal/database"
)

// listCoHost is one confirmed co-host as a list row names it: enough to
// write the name, nothing about the handshake (no can_edit, no
// requested_by; docs/adr/032).
type listCoHost struct {
	Name string `json:"name"`
	Slug string `json:"slug"`
}

// coHostsAmong reads the confirmed co-hosts of a page of events in one
// query, in the order the event page's "Hosted by" line names them. It
// states exactly what eventLinksForViewer states to a reader on neither
// side of a link: confirmed links to patches that still exist. A pending
// link is never on a list row.
func coHostsAmong(db *database.DB, eventIDs []string) map[string][]listCoHost {
	hosts := map[string][]listCoHost{}
	if len(eventIDs) == 0 {
		return hosts
	}
	args := make([]interface{}, 0, len(eventIDs))
	for _, id := range eventIDs {
		args = append(args, id)
	}
	rows, err := db.Query(
		`SELECT l.event_id, n.name, n.slug
		 FROM event_links l JOIN nodes n ON l.node_id = n.id
		 WHERE l.status = 'confirmed' AND n.status IN ('active','unclaimed') AND n.removed_at IS NULL
		   AND l.event_id IN (?`+strings.Repeat(",?", len(eventIDs)-1)+`)
		 ORDER BY l.created_at`, args...)
	if err != nil {
		return hosts
	}
	defer rows.Close()
	for rows.Next() {
		var id string
		var h listCoHost
		if rows.Scan(&id, &h.Name, &h.Slug) == nil {
			hosts[id] = append(hosts[id], h)
		}
	}
	return hosts
}
