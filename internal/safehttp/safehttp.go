// Package safehttp provides the SSRF-guarded HTTP client used for every
// outbound fetch of a URL that someone outside the instance can influence:
// ActivityPub actor documents (inbound keyIds, user-supplied remote
// follows) and event source feeds (admin-supplied calendar URLs). Fetching
// such a URL must never become a probe of the host's own network.
package safehttp

import (
	"context"
	"fmt"
	"net"
	"net/http"
	"net/netip"
	"strings"
	"sync/atomic"
	"syscall"
	"time"
)

// allowPrivateAddresses disables the guard below. Off in production; a
// seam for tests and for deliberately federating loopback dev instances.
var allowPrivateAddresses atomic.Bool

// SetAllowPrivateAddresses toggles the private-address guard and returns
// the previous value so callers can restore it.
func SetAllowPrivateAddresses(v bool) bool {
	return allowPrivateAddresses.Swap(v)
}

// AllowPrivateAddresses reports whether the private-address guard is
// currently lifted (tests and loopback dev federation only).
func AllowPrivateAddresses() bool {
	return allowPrivateAddresses.Load()
}

// nonPublicPrefixes lists RFC 6890 special-purpose IPv4 and IPv6 address blocks
// that must never be reached by outbound SSRF-guarded fetches, beyond the basic
// helpers on netip.Addr (including CGNAT/Tailscale/Alibaba metadata 100.64.0.0/10,
// 0.0.0.0/8, TEST-NETs, benchmarking, reserved, and IPv6 transition ranges).
var nonPublicPrefixes = []netip.Prefix{
	// IPv4
	netip.MustParsePrefix("0.0.0.0/8"),
	netip.MustParsePrefix("10.0.0.0/8"),
	netip.MustParsePrefix("100.64.0.0/10"),
	netip.MustParsePrefix("127.0.0.0/8"),
	netip.MustParsePrefix("169.254.0.0/16"),
	netip.MustParsePrefix("172.16.0.0/12"),
	netip.MustParsePrefix("192.0.0.0/24"),
	netip.MustParsePrefix("192.0.2.0/24"),
	netip.MustParsePrefix("192.168.0.0/16"),
	netip.MustParsePrefix("198.18.0.0/15"),
	netip.MustParsePrefix("198.51.100.0/24"),
	netip.MustParsePrefix("203.0.113.0/24"),
	netip.MustParsePrefix("224.0.0.0/4"),
	netip.MustParsePrefix("240.0.0.0/4"),
	netip.MustParsePrefix("255.255.255.255/32"),
	// IPv6
	netip.MustParsePrefix("::/128"),
	netip.MustParsePrefix("::1/128"),
	netip.MustParsePrefix("100::/64"),
	netip.MustParsePrefix("64:ff9b::/96"),
	netip.MustParsePrefix("64:ff9b:1::/48"),
	netip.MustParsePrefix("2001::/32"),
	netip.MustParsePrefix("2001:db8::/32"),
	netip.MustParsePrefix("2002::/16"),
	netip.MustParsePrefix("fc00::/7"),
	netip.MustParsePrefix("fe80::/10"),
	netip.MustParsePrefix("ff00::/8"),
}

// isPublicAddr reports whether addr is a globally routable public unicast
// address. IPv4-mapped IPv6 addresses are unmapped first so IPv4 deny-lists
// apply uniformly.
func isPublicAddr(addr netip.Addr) bool {
	addr = addr.Unmap().WithZone("")
	if !addr.IsValid() {
		return false
	}
	if addr.IsLoopback() || addr.IsPrivate() || addr.IsLinkLocalUnicast() ||
		addr.IsLinkLocalMulticast() || addr.IsInterfaceLocalMulticast() ||
		addr.IsMulticast() || addr.IsUnspecified() {
		return false
	}
	for _, p := range nonPublicPrefixes {
		if p.Contains(addr) {
			return false
		}
	}
	return true
}

// GuardedDialContext dials like net.Dialer but refuses non-public
// addresses at connect time — after DNS resolution, so DNS-rebinding to a
// private IP is caught, and inside the transport, so redirects are
// covered by the same check.
func GuardedDialContext(ctx context.Context, network, addr string) (net.Conn, error) {
	d := &net.Dialer{
		Timeout: 10 * time.Second,
		Control: func(_, address string, _ syscall.RawConn) error {
			host, _, err := net.SplitHostPort(address)
			if err != nil {
				return fmt.Errorf("ssrf guard: %w", err)
			}
			parsed, err := netip.ParseAddr(host)
			if err != nil {
				return fmt.Errorf("ssrf guard: unparseable address %q", host)
			}
			if !allowPrivateAddresses.Load() && !isPublicAddr(parsed) {
				return fmt.Errorf("ssrf guard: refusing non-public address %s", parsed)
			}
			return nil
		},
	}
	return d.DialContext(ctx, network, addr)
}

const maxRedirects = 5

// CheckRedirect enforces redirect safety on guarded clients: caps hops at 5,
// refuses non-http(s) schemes, blocks https→http downgrades in production, and
// strips sensitive auth headers (Signature, Authorization) across redirects.
func CheckRedirect(req *http.Request, via []*http.Request) error {
	if len(via) >= maxRedirects {
		return fmt.Errorf("ssrf guard: stopped after %d redirects", maxRedirects)
	}
	if !strings.EqualFold(req.URL.Scheme, "http") && !strings.EqualFold(req.URL.Scheme, "https") {
		return fmt.Errorf("ssrf guard: refusing redirect to scheme %q", req.URL.Scheme)
	}
	if !allowPrivateAddresses.Load() && len(via) > 0 &&
		strings.EqualFold(via[len(via)-1].URL.Scheme, "https") &&
		!strings.EqualFold(req.URL.Scheme, "https") {
		return fmt.Errorf("ssrf guard: refusing https to %s downgrade", req.URL.Scheme)
	}
	req.Header.Del("Signature")
	req.Header.Del("Authorization")
	return nil
}

// NewClient returns an HTTP client whose every connection — including
// ones reached via redirect — passes the private-address guard.
func NewClient(timeout time.Duration) *http.Client {
	return &http.Client{
		Timeout: timeout,
		Transport: &http.Transport{
			DialContext:           GuardedDialContext,
			TLSHandshakeTimeout:   10 * time.Second,
			ResponseHeaderTimeout: 10 * time.Second,
		},
		CheckRedirect: CheckRedirect,
	}
}
