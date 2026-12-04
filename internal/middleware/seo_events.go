package middleware

import (
	"net/url"
	"strings"
	"time"
)

// The events page carries its view in the query string (#507,
// web/src/lib/eventsUrl.js): `when` names a relative preset, `from`/`to` a
// custom range, `tags` a comma list and `q` the search text. These are read
// the same way here as there, so a shared link's preview names the list the
// link opens.

// eventsWhenPhrases is web/src/lib/eventsUrl.js WHEN_PRESETS, in words. A
// preset stays relative in the title too: "this weekend" is true whenever
// the preview is read, where the dates it meant when the link was copied
// would not be.
var eventsWhenPhrases = map[string]string{
	"today":    "today",
	"tomorrow": "tomorrow",
	"weekend":  "this weekend",
	"week":     "this week",
	"nextweek": "next week",
	"month":    "this month",
}

// eventsPreviewMaxTags bounds how many tags one request looks up, since this
// runs for every page load with no session and the query is the requester's.
const eventsPreviewMaxTags = 5

// eventsListPreview returns the link-preview title for an events list and
// the canonical query string for its og:url ("" for the bare page).
//
// Only what the server can vouch for reaches the title: a known preset, a
// real date, and tags in the approved vocabulary (tagExists). The search
// text never does. The title is shown under this quilt's name on whatever
// site the link is posted to, so free text from a URL would let anybody put
// words in the quilt's mouth.
func eventsListPreview(q url.Values, myQuilt bool, tagExists func(string) bool) (title, canonical string) {
	var b strings.Builder
	if myQuilt {
		b.WriteString("My Quilt events")
	} else {
		b.WriteString("Events")
	}
	out := url.Values{}

	when := q.Get("when")
	from, to := q.Get("from"), q.Get("to")
	if phrase, ok := eventsWhenPhrases[when]; ok {
		b.WriteString(" " + phrase)
		out.Set("when", when)
	} else if validDay(from) {
		if !validDay(to) {
			to = ""
		}
		if to != "" && to < from {
			from, to = to, from
		}
		b.WriteString(" from " + from)
		out.Set("from", from)
		if to != "" {
			b.WriteString(" to " + to)
			out.Set("to", to)
		}
	}

	var tags []string
	seen := map[string]bool{}
	for _, raw := range strings.Split(q.Get("tags"), ",") {
		tag := strings.ToLower(strings.TrimSpace(raw))
		if tag == "" || seen[tag] {
			continue
		}
		seen[tag] = true
		if len(seen) > eventsPreviewMaxTags {
			break
		}
		if tagExists(tag) {
			tags = append(tags, tag)
		}
	}
	if len(tags) > 0 {
		b.WriteString(" tagged " + orList(tags))
		out.Set("tags", strings.Join(tags, ","))
	}

	if s := strings.TrimSpace(q.Get("q")); s != "" {
		out.Set("q", s)
	}

	// url.Values.Encode sorts by key; the comma inside a tag list reads
	// plainly, as the page writes it.
	return b.String(), strings.ReplaceAll(out.Encode(), "%2C", ",")
}

func validDay(s string) bool {
	if len(s) != len("2006-01-02") {
		return false
	}
	_, err := time.Parse("2006-01-02", s)
	return err == nil
}

// orList joins names the way the filter combines them: an event matches if
// its patch wears any one of them.
func orList(names []string) string {
	switch len(names) {
	case 0:
		return ""
	case 1:
		return names[0]
	}
	return strings.Join(names[:len(names)-1], ", ") + " or " + names[len(names)-1]
}
