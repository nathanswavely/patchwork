package safehttp

import (
	"net/http"
	"net/http/httptest"
	"net/netip"
	"strings"
	"testing"
	"time"
)

func TestIsPublicAddr_RFC6890SpecialPurposeRanges(t *testing.T) {
	blocked := []string{
		"0.0.0.0",
		"0.1.2.3",
		"10.0.0.1",
		"100.64.0.1",
		"100.100.100.200",
		"100.127.255.254",
		"127.0.0.1",
		"169.254.169.254",
		"172.16.0.1",
		"192.0.0.1",
		"192.0.2.1",
		"192.168.1.1",
		"198.18.0.1",
		"198.19.255.254",
		"198.51.100.1",
		"203.0.113.1",
		"224.0.0.1",
		"240.0.0.1",
		"255.255.255.255",
		"::",
		"::1",
		"100::1",
		"64:ff9b::1",
		"2001::1",
		"2001:db8::1",
		"2002:c000:0201::1",
		"fc00::1",
		"fe80::1",
		"ff02::1",
		"::ffff:100.64.0.1",
		"::ffff:127.0.0.1",
		"::ffff:169.254.169.254",
	}
	for _, s := range blocked {
		addr := netip.MustParseAddr(s)
		if isPublicAddr(addr) {
			t.Errorf("expected %s to be refused as non-public", s)
		}
	}

	allowed := []string{
		"1.1.1.1",
		"8.8.8.8",
		"93.184.216.34",
		"100.63.255.255",
		"100.128.0.1",
		"2606:4700:4700::1111",
		"::ffff:93.184.216.34",
	}
	for _, s := range allowed {
		addr := netip.MustParseAddr(s)
		if !isPublicAddr(addr) {
			t.Errorf("expected %s to be allowed as public", s)
		}
	}
}

func TestCheckRedirect_Policy(t *testing.T) {
	prev := SetAllowPrivateAddresses(false)
	defer SetAllowPrivateAddresses(prev)

	// Blocks https -> http downgrade.
	httpsReq, _ := http.NewRequest("GET", "https://example.com/a", nil)
	httpReq, _ := http.NewRequest("GET", "http://example.com/b", nil)
	if err := CheckRedirect(httpReq, []*http.Request{httpsReq}); err == nil || !strings.Contains(err.Error(), "downgrade") {
		t.Fatalf("expected downgrade error, got %v", err)
	}

	// Strips Signature and Authorization on redirect.
	nextReq, _ := http.NewRequest("GET", "https://example.com/c", nil)
	nextReq.Header.Set("Signature", `keyId="k",signature="s"`)
	nextReq.Header.Set("Authorization", "Bearer secret")
	if err := CheckRedirect(nextReq, []*http.Request{httpsReq}); err != nil {
		t.Fatalf("unexpected error on valid https redirect: %v", err)
	}
	if nextReq.Header.Get("Signature") != "" || nextReq.Header.Get("Authorization") != "" {
		t.Fatalf("expected Signature and Authorization stripped, got Signature=%q Authorization=%q",
			nextReq.Header.Get("Signature"), nextReq.Header.Get("Authorization"))
	}

	// Caps redirects at 5.
	via5 := make([]*http.Request, 5)
	for i := range via5 {
		via5[i] = httpsReq
	}
	if err := CheckRedirect(nextReq, via5); err == nil || !strings.Contains(err.Error(), "5 redirects") {
		t.Fatalf("expected 5-redirect cap error, got %v", err)
	}
}

func TestNewClient_SetsTimeoutsAndStripsAuthOnRedirect(t *testing.T) {
	var seenSig, seenAuth string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/start" {
			http.Redirect(w, r, "/end", http.StatusFound)
			return
		}
		seenSig = r.Header.Get("Signature")
		seenAuth = r.Header.Get("Authorization")
		w.WriteHeader(http.StatusOK)
	}))
	defer srv.Close()

	client := NewClient(5 * time.Second)
	tr, ok := client.Transport.(*http.Transport)
	if !ok {
		t.Fatalf("expected *http.Transport, got %T", client.Transport)
	}
	if tr.TLSHandshakeTimeout <= 0 || tr.ResponseHeaderTimeout <= 0 {
		t.Fatalf("expected positive transport timeouts, got TLS=%v Header=%v", tr.TLSHandshakeTimeout, tr.ResponseHeaderTimeout)
	}

	prev := SetAllowPrivateAddresses(true)
	defer SetAllowPrivateAddresses(prev)

	req, _ := http.NewRequest("GET", srv.URL+"/start", nil)
	req.Header.Set("Signature", `keyId="test"`)
	req.Header.Set("Authorization", "Bearer tok")
	resp, err := client.Do(req)
	if err != nil {
		t.Fatalf("client.Do: %v", err)
	}
	_ = resp.Body.Close()
	if seenSig != "" || seenAuth != "" {
		t.Fatalf("auth headers leaked across redirect: Signature=%q Authorization=%q", seenSig, seenAuth)
	}
}
