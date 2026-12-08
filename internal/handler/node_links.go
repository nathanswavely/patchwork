package handler

import (
	"encoding/json"
	"fmt"
	"net/url"
	"regexp"
	"strings"

	"github.com/patchwork-toolkit/patchwork/internal/model"
)

// A patch's links and its website are rendered as hrefs on a public page,
// and since docs/adr/2026-12-06-a-short-domain-is-a-way-in.md they are the
// buttons a visitor off a short link is there to press. They follow the
// rule events.event_url follows (docs/adr/079): http(s) only, checked at
// every write path. Before that record nothing checked them at all, and a
// patch admin could store `javascript:` behind a button.
const (
	// A link list is one screen of buttons, not a directory.
	maxNodeLinks = 20
	// A label is the words on a button.
	maxNodeLinkLabel = 60
	maxNodeLinkURL   = maxEventURL
)

// hasURLScheme matches anything that opens with a scheme: `https://x`,
// `mailto:x`, `javascript:x`.
var hasURLScheme = regexp.MustCompile(`^[A-Za-z][A-Za-z0-9+.-]*:`)

// normalizeLinkURL returns the address to store, or a message a person can
// act on. Empty in is empty out. An address typed without a scheme
// ("theselvage.com", which is how people type them and what the website
// field has always accepted) gains https://; any scheme other than http or
// https is refused.
func normalizeLinkURL(raw string) (string, string) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return "", ""
	}
	const bad = "that doesn't look like a link. It should start with https://"
	if len(raw) > maxNodeLinkURL {
		return "", "that link is too long"
	}
	// "localhost:8080" also opens with what reads as a scheme, so a scheme
	// only counts as one when it is not followed by a port number.
	if !hasURLScheme.MatchString(raw) || schemelessHostPort.MatchString(raw) {
		raw = "https://" + raw
	}
	u, err := url.Parse(raw)
	if err != nil || u.Host == "" || strings.ContainsAny(u.Host, " \t") {
		return "", bad
	}
	if u.Scheme != "https" && u.Scheme != "http" {
		return "", bad
	}
	return raw, ""
}

// schemelessHostPort matches a host and port typed with no scheme.
var schemelessHostPort = regexp.MustCompile(`^[A-Za-z0-9.-]+:[0-9]+(/|$)`)

// normalizeNodeLinks checks a whole link list and returns it ready to
// store: addresses normalized, labels trimmed, entries with no address
// dropped. The second value is a message for a 400, empty when the list
// stands.
func normalizeNodeLinks(in []model.NodeLink) ([]model.NodeLink, string) {
	out := make([]model.NodeLink, 0, len(in))
	for _, l := range in {
		u, msg := normalizeLinkURL(l.URL)
		if msg != "" {
			return nil, msg
		}
		if u == "" {
			continue
		}
		label := strings.TrimSpace(l.Label)
		if len([]rune(label)) > maxNodeLinkLabel {
			return nil, fmt.Sprintf("a link's label can be at most %d characters", maxNodeLinkLabel)
		}
		out = append(out, model.NodeLink{URL: u, Label: label})
	}
	if len(out) > maxNodeLinks {
		return nil, fmt.Sprintf("a patch can have at most %d links", maxNodeLinks)
	}
	return out, ""
}

// normalizeProfileLinks is normalizeNodeLinks for a person's profile: the
// same addresses, labels and cap, with the cap's message naming a profile.
// One rule for both because both are drawn as hrefs on a public page.
func normalizeProfileLinks(in []model.NodeLink) ([]model.NodeLink, string) {
	filled := 0
	for _, l := range in {
		if strings.TrimSpace(l.URL) != "" {
			filled++
		}
	}
	if filled > maxNodeLinks {
		return nil, fmt.Sprintf("a profile can have at most %d links", maxNodeLinks)
	}
	return normalizeNodeLinks(in)
}

// nodeLinksFromJSON reads the `links` value of a PATCH body, which arrives
// as decoded JSON and not as a typed struct. Anything that is not a list
// of {url, label} objects is refused: the column used to store whatever it
// was sent.
func nodeLinksFromJSON(val interface{}) ([]model.NodeLink, string) {
	if val == nil {
		return []model.NodeLink{}, ""
	}
	raw, err := json.Marshal(val)
	if err != nil {
		return nil, "links must be a list of links"
	}
	var links []model.NodeLink
	if err := json.Unmarshal(raw, &links); err != nil {
		return nil, "links must be a list of links"
	}
	return normalizeNodeLinks(links)
}

// readableNodeLinks is the read-side half: rows written before the check
// existed may hold anything, so a link that would not pass today is left
// out of every response and never reaches an href.
func readableNodeLinks(in []model.NodeLink) []model.NodeLink {
	out := make([]model.NodeLink, 0, len(in))
	for _, l := range in {
		u, msg := normalizeLinkURL(l.URL)
		if msg != "" || u == "" {
			continue
		}
		out = append(out, model.NodeLink{URL: u, Label: l.Label})
	}
	return out
}
