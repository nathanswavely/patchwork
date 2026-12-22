package mail

import (
	"io"
	"mime"
	"mime/multipart"
	"mime/quotedprintable"
	netmail "net/mail"
	"strings"
	"testing"
)

func parts(t *testing.T, raw []byte) (netmail.Header, map[string]string) {
	t.Helper()
	msg, err := netmail.ReadMessage(strings.NewReader(string(raw)))
	if err != nil {
		t.Fatal(err)
	}
	_, params, err := mime.ParseMediaType(msg.Header.Get("Content-Type"))
	if err != nil {
		t.Fatal(err)
	}
	out := map[string]string{}
	mr := multipart.NewReader(msg.Body, params["boundary"])
	for {
		p, err := mr.NextPart()
		if err == io.EOF {
			break
		}
		if err != nil {
			t.Fatal(err)
		}
		// multipart decodes quoted-printable itself and drops the header.
		var r io.Reader = p
		if p.Header.Get("Content-Transfer-Encoding") == "quoted-printable" {
			r = quotedprintable.NewReader(p)
		}
		body, err := io.ReadAll(r)
		if err != nil {
			t.Fatal(err)
		}
		kind, _, _ := mime.ParseMediaType(p.Header.Get("Content-Type"))
		out[kind] = string(body)
	}
	return msg.Header, out
}

func TestBuild_APatchEmailWearsItsBlockAndTheQuiltSignsOff(t *testing.T) {
	h, p := parts(t, Build(Message{
		From: "hello@quilt.example", FromName: "Lancaster Patchwork", To: "a@b.example",
		Subject: "Your membership in NOT FROM HERE 🛸 was approved", Domain: "quilt.example",
		QuiltName: "Lancaster Patchwork", QuiltIconURL: "https://quilt.example/icon.png",
		PatchName: "NOT FROM HERE 🛸", PatchTileURL: "https://quilt.example/tile.png",
		Title: "Approved <now>", LinkURL: "https://quilt.example/x?a=1&b=2", LinkLabel: "View",
		FooterURL: "https://quilt.example/settings", FooterLabel: "Notification settings",
	}))
	from, err := netmail.ParseAddress(h.Get("From"))
	if err != nil || from.Name != "Lancaster Patchwork" || from.Address != "hello@quilt.example" {
		t.Errorf("From = %q (%v), want the quilt's name before the address", h.Get("From"), err)
	}
	subject, err := new(mime.WordDecoder).DecodeHeader(h.Get("Subject"))
	if err != nil || subject != "Your membership in NOT FROM HERE 🛸 was approved" {
		t.Errorf("Subject decodes to %q (%v)", subject, err)
	}
	if h.Get("Date") == "" || !strings.HasSuffix(h.Get("Message-ID"), "@quilt.example>") {
		t.Errorf("Date %q, Message-ID %q", h.Get("Date"), h.Get("Message-ID"))
	}
	html := p["text/html"]
	for _, want := range []string{
		`src="https://quilt.example/tile.png"`, `src="https://quilt.example/icon.png"`,
		"NOT FROM HERE 🛸", "Approved &lt;now&gt;", `href="https://quilt.example/x?a=1&amp;b=2"`, msgPrimary,
	} {
		if !strings.Contains(html, want) {
			t.Errorf("HTML part lacks %q", want)
		}
	}
	if strings.Index(html, "tile.png") > strings.Index(html, "icon.png") {
		t.Error("the patch's block should come before the quilt's icon")
	}
	if text := p["text/plain"]; !strings.Contains(text, "Approved <now>") || !strings.Contains(text, "https://quilt.example/x?a=1&b=2") {
		t.Errorf("text part: %q", text)
	}
}

func TestBuild_AnEmailAboutNoPatchIsHeadedByTheQuilt(t *testing.T) {
	_, p := parts(t, Build(Message{
		From: "Quilt <hello@quilt.example>", FromName: "Ignored", To: "a@b.example", Subject: "s",
		QuiltName: "Lancaster Patchwork", QuiltIconURL: "https://quilt.example/icon.png", Title: "A report needs review",
	}))
	html := p["text/html"]
	if strings.Contains(html, "tile.png") || strings.Index(html, "icon.png") > strings.Index(html, "A report needs review") {
		t.Errorf("want the quilt's icon above the title and no block: %s", html)
	}
}

func TestFromHeader_LeavesAWrittenNameAlone(t *testing.T) {
	if got := fromHeader("Quilt <hello@quilt.example>", "Other"); got != "Quilt <hello@quilt.example>" {
		t.Errorf("got %q", got)
	}
	if got := fromHeader("hello@quilt.example", ""); got != "hello@quilt.example" {
		t.Errorf("got %q", got)
	}
}
