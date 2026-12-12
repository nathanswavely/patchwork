package main

import (
	"bytes"
	"net/http"
	"net/http/httptest"
	"sort"
	"strings"
	"testing"

	"github.com/patchwork-toolkit/patchwork/internal/auth"
	"github.com/patchwork-toolkit/patchwork/internal/middleware"
)

// A suspended account signs in to one page
// (docs/adr/2026-12-12-a-suspended-account-signs-in-to-one-page.md). Off
// that page its session is worth nothing a signed-out visitor does not
// already have: every route either refuses it as suspended or answers it
// exactly as it answers nobody. This walks the whole table, reads included,
// because the reads are what suspension used to leave open.
func TestASuspendedSessionGetsNothingAVisitorWouldNot(t *testing.T) {
	f := newRouteFixture(t)

	// The patch's own admin, suspended: the account with the most to read.
	f.exec(t, `UPDATE users SET suspended_at = strftime('%Y-%m-%dT%H:%M:%fZ','now') WHERE id = ?`, f.ids["userId"])
	token, err := auth.CreateSession(f.db, f.ids["userId"], "127.0.0.1", "route-walk")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := auth.GrantSudo(f.db, token); err != nil {
		t.Fatal(err)
	}

	allowed := map[string]bool{}
	for _, p := range middleware.SuspendedRoutes() {
		allowed[p] = true
	}

	var walked, refusedAsSuspended int
	for _, rt := range f.routes {
		if rt.Method == "" {
			continue
		}
		key := rt.Method + " " + rt.Pattern
		if allowed[key] {
			continue
		}
		walked++
		anonCode, anonBody := f.callAnyPath(rt, "")
		code, body := f.callAnyPath(rt, token)
		if code == http.StatusTooManyRequests || anonCode == http.StatusTooManyRequests {
			continue
		}
		if code == http.StatusForbidden && strings.Contains(body, `"suspended":true`) {
			refusedAsSuspended++
			continue
		}
		if code != anonCode {
			t.Errorf("%s answered a suspended session %d and a visitor %d: %s", key, code, anonCode, snippet(body))
			continue
		}
		if rt.Method == http.MethodGet && code == http.StatusOK && body != anonBody {
			t.Errorf("%s handed a suspended session a different page than a visitor gets:\n suspended: %s\n visitor:   %s", key, snippet(body), snippet(anonBody))
		}
	}
	if walked < 200 {
		t.Fatalf("only %d routes were walked, so the route table did not come through", walked)
	}
	// Most routes sit behind AuthRequired. If few are refused as suspended,
	// the session is not reaching the middleware and the walk proves nothing.
	if refusedAsSuspended*2 < walked {
		t.Errorf("only %d of %d routes refused the session as suspended", refusedAsSuspended, walked)
	}
	t.Logf("walked %d routes; %d refused as suspended, the rest answered as to a visitor", walked, refusedAsSuspended)
}

// Every route on the page is a route the server has.
func TestTheSuspendedPageRoutesAreRegistered(t *testing.T) {
	f := newRouteFixture(t)
	registered := map[string]bool{}
	for _, rt := range f.routes {
		registered[rt.Method+" "+rt.Pattern] = true
	}
	var stale []string
	for _, p := range middleware.SuspendedRoutes() {
		if !registered[p] {
			stale = append(stale, p)
		}
	}
	sort.Strings(stale)
	for _, p := range stale {
		t.Errorf("a suspended session may reach %s, which is not registered", p)
	}
}

// callAnyPath is call for a walk that covers reads too: a wildcard the
// fixture has no row for gets an id that names nothing, which both callers
// meet the same way, rather than failing the walk.
func (f *routeFixture) callAnyPath(rt route, token string) (int, string) {
	segs := strings.Split(strings.TrimPrefix(rt.Pattern, "/"), "/")
	for i, seg := range segs {
		if !strings.HasPrefix(seg, "{") {
			continue
		}
		name := strings.Trim(seg, "{}.")
		key := name
		if name == "id" && i > 0 {
			key = segs[i-1]
		}
		if v, ok := f.ids[rt.Pattern+" {"+name+"}"]; ok {
			segs[i] = v
		} else if v, ok := f.ids[key]; ok {
			segs[i] = v
		} else {
			segs[i] = "0190f000-0000-7000-8000-000000000000"
		}
	}
	var body []byte
	if rt.Method != http.MethodDelete && rt.Method != http.MethodGet {
		body = routeBody(rt.Method + " " + rt.Pattern)
	}
	r := httptest.NewRequest(rt.Method, "/"+strings.Join(segs, "/"), bytes.NewReader(body))
	r.Header.Set("Content-Type", "application/json")
	r.Header.Set("X-Patchwork-Request", "true")
	if token != "" {
		r.AddCookie(&http.Cookie{Name: auth.CookieName, Value: token})
	}
	w := httptest.NewRecorder()
	f.mux.ServeHTTP(w, r)
	return w.Code, w.Body.String()
}
