package handler

import (
	"fmt"
	"io"
	"net/http"
	"strings"

	"golang.org/x/net/html"
)

// Meta-tag verification for a claim (docs/adr/030): fetching the verified
// domain's home page and finding the patchwork-verify tag in its <head>.
// Split out of claims.go to keep that file under its size ceiling.

// fetchClaimPage fetches https://<verificationDomain> for meta_tag
// verification, requiring HTTP 200 and restricting redirects to HTTPS on the
// same verification domain (or its www. host). Reads at most 256KB.
func fetchClaimPage(verificationDomain string) (string, error) {
	wantHost := strings.ToLower(verificationDomain)
	origCheckRedirect := ClaimHTTPClient.CheckRedirect
	client := *ClaimHTTPClient
	client.CheckRedirect = func(req *http.Request, via []*http.Request) error {
		if origCheckRedirect != nil {
			if err := origCheckRedirect(req, via); err != nil {
				return err
			}
		} else if len(via) >= 5 {
			return fmt.Errorf("too many redirects")
		}
		if !strings.EqualFold(req.URL.Scheme, "https") {
			return fmt.Errorf("refusing non-https redirect")
		}
		host := strings.ToLower(req.URL.Hostname())
		if host != wantHost && host != "www."+wantHost {
			return fmt.Errorf("refusing cross-domain redirect to %q", host)
		}
		return nil
	}

	resp, err := client.Get("https://" + verificationDomain)
	if err != nil {
		return "", err
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusOK {
		return "", fmt.Errorf("unexpected status %d", resp.StatusCode)
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, 256*1024))
	if err != nil {
		return "", err
	}
	return string(body), nil
}

// hasVerificationMetaTag parses htmlBody as HTML5 and reports whether <head>
// contains a direct <meta name="patchwork-verify" content="<token>"> element.
func hasVerificationMetaTag(htmlBody, token string) bool {
	if token == "" {
		return false
	}
	doc, err := html.Parse(strings.NewReader(htmlBody))
	if err != nil {
		return false
	}
	head := findHeadNode(doc)
	if head == nil {
		return false
	}
	for c := head.FirstChild; c != nil; c = c.NextSibling {
		if c.Type != html.ElementNode || c.Data != "meta" {
			continue
		}
		var name, content string
		for _, a := range c.Attr {
			switch strings.ToLower(a.Key) {
			case "name":
				name = a.Val
			case "content":
				content = a.Val
			}
		}
		if strings.EqualFold(strings.TrimSpace(name), "patchwork-verify") && content == token {
			return true
		}
	}
	return false
}

func findHeadNode(n *html.Node) *html.Node {
	if n.Type == html.ElementNode && n.Data == "head" {
		return n
	}
	for c := n.FirstChild; c != nil; c = c.NextSibling {
		if c.Type == html.ElementNode && c.Data == "body" {
			continue
		}
		if found := findHeadNode(c); found != nil {
			return found
		}
	}
	return nil
}
