package eventsource

import (
	"bytes"
	"encoding/xml"
	"io"
	"net/url"
	"strings"
)

// A news feed (RSS or Atom) is not read as a calendar: its items carry a
// publication date, not a start time, and dates guessed out of prose make
// wrong events, which are worse than none (docs/adr/031, Rejected
// alternatives). But people paste one into a calendar field all the same,
// because "feed" is the word they have for it, and the site that publishes
// an events feed is usually one Patchwork can already read: a Squarespace
// events collection, The Events Calendar on WordPress, or a page with
// schema.org markup.
//
// So a pasted news feed is followed to the site it names, and the usual
// detection runs there (docs/adr/2026-12-08-a-news-feed-points-at-its-calendar.md).
// If the site has a calendar, that site becomes the source's address, so the
// admin reads what is actually fetched. If it does not, the error says what
// the address was instead of reporting an ICS parse failure.

// NewsFeedError is the failure for a pasted RSS or Atom feed whose site
// offers no calendar Patchwork can read. Site is the address the feed
// named, or empty when it named none.
type NewsFeedError struct {
	Site string
}

func (e *NewsFeedError) Error() string {
	if e.Site == "" {
		return "this is a news feed (RSS or Atom), not a calendar, and it does not say which site it belongs to"
	}
	return "this is a news feed (RSS or Atom), not a calendar, and its site (" + e.Site + ") has no calendar Patchwork can read"
}

// newsFeedLink is a link element as both formats write it: RSS puts the
// address in the text, Atom in href, and an RSS 2.0 feed often carries an
// atom:link rel="self" beside its own link.
type newsFeedLink struct {
	Href string `xml:"href,attr"`
	Rel  string `xml:"rel,attr"`
	Type string `xml:"type,attr"`
	Text string `xml:",chardata"`
}

type rssDocument struct {
	Channel struct {
		Links []newsFeedLink `xml:"link"`
	} `xml:"channel"`
}

type atomDocument struct {
	Links []newsFeedLink `xml:"link"`
}

// newsFeedSite reports whether body is an RSS or Atom document and, if so,
// the http(s) address of the site it belongs to, resolved against the
// feed's own address. A feed that names only itself names no site.
func newsFeedSite(feedURL string, body []byte) (site string, isFeed bool) {
	root := newsFeedRoot(body)
	var candidates []string
	switch root {
	case "rss", "RDF":
		// RSS 0.9x/2.0 (<rss><channel>) and RSS 1.0 (<rdf:RDF><channel>).
		var doc rssDocument
		if err := newsFeedDecoder(body).Decode(&doc); err != nil {
			return "", true
		}
		for _, l := range doc.Channel.Links {
			// An atom:link is self-closing with an href; the channel's
			// own link is the one with text.
			if t := strings.TrimSpace(l.Text); t != "" {
				candidates = append(candidates, t)
			}
		}
	case "feed":
		var doc atomDocument
		if err := newsFeedDecoder(body).Decode(&doc); err != nil {
			return "", true
		}
		for _, l := range doc.Links {
			// rel defaults to alternate in Atom; self is the feed itself.
			if (l.Rel == "" || l.Rel == "alternate") && strings.TrimSpace(l.Href) != "" {
				candidates = append(candidates, strings.TrimSpace(l.Href))
			}
		}
	default:
		return "", false
	}

	base, err := url.Parse(feedURL)
	if err != nil {
		return "", true
	}
	for _, c := range candidates {
		ref, err := url.Parse(c)
		if err != nil {
			continue
		}
		u := base.ResolveReference(ref)
		if (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
			continue
		}
		u.Fragment = ""
		if u.String() == base.String() {
			continue
		}
		return u.String(), true
	}
	return "", true
}

// newsFeedRoot returns the local name of the document's first element, or
// "" for anything that is not XML. An ICS body has no element at all, and an
// HTML page's root is html, so neither is mistaken for a feed.
func newsFeedRoot(body []byte) string {
	trimmed := bytes.TrimSpace(bytes.TrimPrefix(body, []byte("\xef\xbb\xbf")))
	if len(trimmed) == 0 || trimmed[0] != '<' {
		return ""
	}
	dec := newsFeedDecoder(trimmed)
	for {
		tok, err := dec.Token()
		if err != nil {
			return ""
		}
		if se, ok := tok.(xml.StartElement); ok {
			return se.Name.Local
		}
	}
}

// newsFeedDecoder is lenient the way real feeds need: HTML entities in
// titles, and charsets other than UTF-8, which are read as-is since only
// the link is wanted and it is ASCII. It must not take xml.HTMLAutoClose:
// link is a void element in HTML, and auto-closing it throws away the
// text where RSS keeps its address.
func newsFeedDecoder(body []byte) *xml.Decoder {
	dec := xml.NewDecoder(bytes.NewReader(body))
	dec.Strict = false
	dec.Entity = xml.HTMLEntity
	dec.CharsetReader = func(_ string, r io.Reader) (io.Reader, error) { return r, nil }
	return dec
}

// isUniqueViolation reports whether a write was refused by a UNIQUE
// constraint. Following a news feed to its site rewrites the address on
// file, and the site may already be attached under its own address.
func isUniqueViolation(err error) bool {
	return err != nil && strings.Contains(err.Error(), "UNIQUE constraint failed")
}
