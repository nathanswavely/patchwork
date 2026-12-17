package handler

import (
	"crypto/sha256"
	"encoding/hex"
	"net/http"
	"sort"
	"strings"
	"time"

	"github.com/patchwork-toolkit/patchwork/internal/clock"
	"github.com/patchwork-toolkit/patchwork/internal/config"
	"github.com/patchwork-toolkit/patchwork/internal/database"
	"github.com/patchwork-toolkit/patchwork/internal/weblink"
)

// feedMaxProposals is the whole feed: a fixed page, never paged, because a
// reader polls the newest and a feed has no cursor.
const feedMaxProposals = 50

// proposalFeedOutcome is the word for how a proposal ended, in the words the
// proposals list's row label uses (ProposalList.svelte rowLabel), or "" while
// it is still open. An open state (voting, awaiting_admin, elsewhere, an
// election taking nominations) has no outcome and so no second feed item.
//
// The feed states the stored outcome and does not count ballots, which is
// where the list's own label can differ: the list calls a born-applied
// change "applied" by counting that it has no ballots, while the feed asks
// whether it was applied at the moment it was created (`direct`, the rule
// the detail page uses). `declined` is a maintainer's decline, which is never
// worded as a vote that failed.
//
// A state nothing writes yet reads as open, and an old row with no state is
// read from its status as the status banner reads it.
func proposalFeedOutcome(state, status string, declined, direct bool) string {
	if state == "" {
		switch status {
		case "open":
			state = "voting"
		case "approved", "passed":
			state = "in_effect"
		default:
			state = status
		}
	}
	switch state {
	case "in_effect", "passed", "approved":
		if direct {
			return "Applied"
		}
		return "Approved"
	case "rejected":
		if declined {
			return "Declined"
		}
		return "Rejected"
	case "lapsed":
		return "Not decided"
	case "unsettled":
		return "Nobody elected"
	case "withdrawn":
		return "Withdrawn"
	default:
		return ""
	}
}

type proposalFeedRow struct {
	ID         string
	Title      string
	Body       string
	Status     string
	State      string
	Declined   bool
	Direct     bool
	SenseCheck bool
	CreatedAt  string
	SettledAt  string
}

// feedItem is one dated thing that happened to a proposal.
type feedItem struct {
	rssItem
	at time.Time
}

// publicProposalFeed loads one patch's feed rows. It exists only where the
// patch is public and active and publishes its record: any other answer is
// the not-found a missing patch gets, so the feed cannot say whether a
// private patch or a closed record is there.
//
// The proposals are the ones an anonymous reader gets from ListProposals with
// status=all, built on the same removal filter: a removal is the room's even
// on a public record. Only the newest and the most recently settled are
// loaded, enough to fill the fixed page. Nothing here reads proposed_body,
// comments, ballots or an author, which is what keeps a members-only
// charter's text and a hidden member's name out of a file that is copied
// around.
func publicProposalFeed(db *database.DB, slug string) (nodeName string, rows []proposalFeedRow, ok bool) {
	var nodeID string
	if err := db.QueryRow(
		`SELECT id, name FROM nodes WHERE slug = ? AND visibility = 'public'
		 AND status = 'active' AND removed_at IS NULL`, slug,
	).Scan(&nodeID, &nodeName); err != nil {
		return "", nil, false
	}
	if !governanceRecordIsPublic(db, nodeID) {
		return "", nil, false
	}
	// A sense check past its window is closed only after verifying the patch
	// is public, active, and publishes its governance record, so anonymous
	// requests against private or closed patches trigger no DB writes.
	closeExpiredSenseChecks(db, nodeID)
	res, err := db.Query(
		`SELECT p.id, p.title, p.body, p.status, COALESCE(p.state,''),
		 p.declined_by IS NOT NULL,
		 (p.status = 'approved' AND COALESCE(p.seats_contested,0) = 0
		  AND p.applied_at IS NOT NULL AND p.applied_at = p.created_at),
		 p.created_at, COALESCE(p.applied_at, p.updated_at), p.sense_check = 1
		 FROM proposals p
		 WHERE p.node_id = ?`+outsiderProposalFilter+` AND p.id IN (
		   SELECT id FROM (SELECT p.id FROM proposals p WHERE p.node_id = ?`+outsiderProposalFilter+`
		     ORDER BY p.id DESC LIMIT ?)
		   UNION
		   SELECT id FROM (SELECT p.id FROM proposals p WHERE p.node_id = ?`+outsiderProposalFilter+`
		     AND p.status != 'open' ORDER BY COALESCE(p.applied_at, p.updated_at) DESC LIMIT ?))`,
		nodeID, nodeID, feedMaxProposals, nodeID, feedMaxProposals)
	if err != nil {
		return "", nil, false
	}
	defer func() { _ = res.Close() }()
	rows = []proposalFeedRow{}
	for res.Next() {
		var p proposalFeedRow
		if err := res.Scan(&p.ID, &p.Title, &p.Body, &p.Status, &p.State, &p.Declined, &p.Direct, &p.CreatedAt, &p.SettledAt, &p.SenseCheck); err != nil {
			return "", nil, false
		}
		rows = append(rows, p)
	}
	if res.Err() != nil {
		return "", nil, false
	}
	return nodeName, rows, true
}

// proposalFeedItems turns proposals into the events a feed reader can tell
// apart. Most readers ignore a changed title on a GUID they have seen, so a
// decision is its own item with its own GUID rather than an edit to the one
// announcing the proposal. A change that was born applied is one event.
func proposalFeedItems(rows []proposalFeedRow, slug, domain string) []rssItem {
	var all []feedItem
	for _, p := range rows {
		link := weblink.Absolute(domain, weblink.Proposal(slug, p.ID))
		desc := excerpt(plainText(p.Body), 300)
		created, cerr := clock.Parse(p.CreatedAt)
		if cerr != nil {
			continue // a proposal with no readable date has no place in a dated feed
		}
		first := "Proposed"
		if p.Direct {
			first = "Applied"
		}
		if p.SenseCheck {
			first = "Sense check"
		}
		all = append(all, feedItem{rssItem{
			Title: first + ": " + p.Title, Link: link, GUID: p.ID + "@" + domain, Description: desc,
			PubDate: created.UTC().Format(time.RFC1123Z),
		}, created})
		if p.Direct {
			continue
		}
		word := proposalFeedOutcome(p.State, p.Status, p.Declined, false)
		if p.SenseCheck && p.State == "sounded" {
			// It closed by the clock, which the schema stores as a
			// withdrawal; the feed says what happened and counts nothing.
			word = "Sense check closed"
		}
		if word == "" {
			continue
		}
		settled, serr := clock.Parse(p.SettledAt)
		if serr != nil {
			settled = created
		}
		all = append(all, feedItem{rssItem{
			Title: word + ": " + p.Title, Link: link, GUID: p.ID + ":outcome@" + domain, Description: desc,
			PubDate: settled.UTC().Format(time.RFC1123Z),
		}, settled})
	}
	sort.SliceStable(all, func(i, j int) bool {
		if !all[i].at.Equal(all[j].at) {
			return all[i].at.After(all[j].at)
		}
		return all[i].GUID > all[j].GUID
	})
	if len(all) > feedMaxProposals {
		all = all[:feedMaxProposals]
	}
	items := make([]rssItem, len(all))
	for i, it := range all {
		items[i] = it.rssItem
	}
	return items
}

// ProposalsRSSFeed handles GET /api/v1/nodes/{slug}/proposals.rss: the
// patch's proposals and decisions for a feed reader, where its record is
// public.
func ProposalsRSSFeed(db *database.DB, cfg *config.Config) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		slug := r.PathValue("slug")
		nodeName, rows, ok := publicProposalFeed(db, slug)
		if !ok {
			http.Error(w, "not found", http.StatusNotFound)
			return
		}
		items := proposalFeedItems(rows, slug, cfg.Instance.Domain)

		// What a subscriber would be shown is what validates: a revised
		// title or a decision changes an item, so it changes the tag.
		var sb strings.Builder
		sb.WriteString(nodeName + "\n")
		for _, it := range items {
			sb.WriteString(it.GUID + "|" + it.Title + "|" + it.PubDate + "|" + it.Description + "\n")
		}
		sum := sha256.Sum256([]byte(sb.String()))
		etag := `"` + hex.EncodeToString(sum[:])[:32] + `"`
		if rssNotModified(w, r, etag) {
			return
		}
		writeRSSBody(w, etag, rssChannel{
			Title:       nodeName + ": proposals",
			Link:        weblink.Absolute(cfg.Instance.Domain, weblink.PatchGovernance(slug)),
			Description: "Proposals from " + nodeName + " on " + cfg.Instance.Name,
			Items:       items,
		})
	}
}
