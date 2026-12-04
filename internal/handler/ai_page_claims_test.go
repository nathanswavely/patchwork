package handler

import (
	"encoding/json"
	"go/ast"
	"go/parser"
	"go/token"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"testing"
)

// These tests hold the AI page's claims true
// (docs/adr/2026-10-20-the-site-says-where-ai-is.md, decision 3). Each one
// fails the build when the code moves and the page has not.

const repoRoot = "../.."

// outboundCall matches the ways Go code here can open a connection to
// another machine: the SSRF-guarded client every fetch goes through, a
// hand-built client, the package-level shortcuts, mail, raw dials and DNS.
var outboundCall = regexp.MustCompile(`safehttp\.|&http\.Client\{|http\.DefaultClient|http\.(Get|Post|Head|PostForm)\(|smtp\.(Dial|SendMail)|net\.Dial|tls\.Dial|net\.Lookup|net\.DefaultResolver`)

// notTheRunningSite are the outbound callers the page does not list, each
// with why: they are not something the site does to or for a visitor.
var notTheRunningSite = map[string]string{
	"internal/safehttp/safehttp.go":       "the guarded client itself; its callers are what the page lists",
	"cmd/patchwork/healthcheck.go":        "the container healthcheck, which calls this server on loopback",
	"cmd/patchwork/verify_attestation.go": "a command an operator runs by hand to check another quilt's attestation",
}

// outboundPackages are packages whose exported functions do the fetching for
// their callers. A handler that calls eventsource.Classify reaches another
// machine as surely as one that calls safehttp itself, but nothing in its own
// source says so, which is how three reasons once went missing from the page
// while this test passed. Which of a package's functions reach the network is
// worked out from its source (networkEntryPoints), so a new one is covered
// the day it is written; the names listed here are the ones known to, and
// the test fails if the analysis stops finding any of them.
var outboundPackages = map[string][]string{
	// The hourly worker, a source synced on attach, an aggregator, a
	// suggested feed probed, a website classified for an introduction.
	"eventsource": {"Sync", "SyncAggregator", "Probe", "Classify", "StartWorker"},
}

// networkEntryPoints returns the exported top-level functions of the package
// in dir that reach outboundCall, directly or through anything else declared
// in the package. A declaration reaches it when its source matches
// outboundCall or names another declaration that does. Names are matched by
// identifier, without type information, so a local variable that shares a
// declaration's name can only make this list longer, never shorter.
func networkEntryPoints(t *testing.T, dir string) []string {
	t.Helper()
	fset := token.NewFileSet()
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}

	type decl struct {
		src  string
		refs map[string]bool
	}
	decls := map[string]*decl{}
	exported := map[string]bool{}
	add := func(name string, node ast.Node, file []byte) {
		d := decls[name]
		if d == nil {
			d = &decl{refs: map[string]bool{}}
			decls[name] = d
		}
		d.src += string(file[fset.Position(node.Pos()).Offset:fset.Position(node.End()).Offset])
		ast.Inspect(node, func(n ast.Node) bool {
			if id, ok := n.(*ast.Ident); ok {
				d.refs[id.Name] = true
			}
			return true
		})
	}
	for _, e := range entries {
		name := e.Name()
		if e.IsDir() || !strings.HasSuffix(name, ".go") || strings.HasSuffix(name, "_test.go") {
			continue
		}
		path := filepath.Join(dir, name)
		file, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		f, err := parser.ParseFile(fset, path, file, 0)
		if err != nil {
			t.Fatal(err)
		}
		for _, dl := range f.Decls {
			switch dl := dl.(type) {
			case *ast.FuncDecl:
				// A method is keyed by its name: a call reaches it as a
				// selector, and the selector's Ident is that name.
				add(dl.Name.Name, dl, file)
				if dl.Recv == nil && dl.Name.IsExported() {
					exported[dl.Name.Name] = true
				}
			case *ast.GenDecl:
				for _, spec := range dl.Specs {
					if vs, ok := spec.(*ast.ValueSpec); ok {
						for _, n := range vs.Names {
							add(n.Name, vs, file)
						}
					}
				}
			}
		}
	}

	reaches := map[string]bool{}
	for name, d := range decls {
		if outboundCall.MatchString(d.src) {
			reaches[name] = true
		}
	}
	for changed := true; changed; {
		changed = false
		for name, d := range decls {
			if reaches[name] {
				continue
			}
			for ref := range d.refs {
				if ref != name && reaches[ref] {
					reaches[name] = true
					changed = true
					break
				}
			}
		}
	}

	var out []string
	for name := range exported {
		if reaches[name] {
			out = append(out, name)
		}
	}
	sort.Strings(out)
	return out
}

func TestEveryOutboundCallerIsOnTheAIPage(t *testing.T) {
	// A call into a package that fetches for its caller is an outbound
	// call from the caller's file.
	var viaPackage []*regexp.Regexp
	for pkg, known := range outboundPackages {
		entries := networkEntryPoints(t, filepath.Join(repoRoot, "internal", pkg))
		t.Logf("%s functions that reach the network: %v", pkg, entries)
		got := map[string]bool{}
		for _, e := range entries {
			got[e] = true
		}
		for _, k := range known {
			if !got[k] {
				t.Errorf("networkEntryPoints no longer sees %s.%s reach the network: the analysis has gone blind, or the function has moved", pkg, k)
			}
		}
		if len(entries) > 0 {
			viaPackage = append(viaPackage, regexp.MustCompile(`\b`+pkg+`\.(`+strings.Join(entries, "|")+`)\b`))
		}
	}
	inOutboundPackage := func(rel string) bool {
		for pkg := range outboundPackages {
			if strings.HasPrefix(rel, "internal/"+pkg+"/") {
				return true
			}
		}
		return false
	}

	listed := map[string]bool{}
	for _, o := range aiPageOutbound {
		for _, f := range o.Files {
			listed[f] = true
		}
	}

	found := map[string]bool{}
	for _, dir := range []string{"internal", "cmd"} {
		err := filepath.WalkDir(filepath.Join(repoRoot, dir), func(path string, d fs.DirEntry, err error) error {
			if err != nil || d.IsDir() || !strings.HasSuffix(path, ".go") || strings.HasSuffix(path, "_test.go") {
				return err
			}
			src, err := os.ReadFile(path)
			if err != nil {
				return err
			}
			rel, _ := filepath.Rel(repoRoot, path)
			rel = filepath.ToSlash(rel)
			outbound := outboundCall.Match(src)
			if !inOutboundPackage(rel) {
				for _, re := range viaPackage {
					outbound = outbound || re.Match(src)
				}
			}
			if !outbound {
				return nil
			}
			found[rel] = true
			if !listed[rel] && notTheRunningSite[rel] == "" {
				t.Errorf("%s reaches another machine and the AI page does not say so: add it to aiPageOutbound with what it talks to, or to notTheRunningSite with why it is not the site", rel)
			}
			return nil
		})
		if err != nil {
			t.Fatal(err)
		}
	}

	// A listed file that no longer reaches anything is a claim gone stale.
	for f := range listed {
		if !found[f] {
			t.Errorf("aiPageOutbound lists %s, which no longer makes an outbound call", f)
		}
	}
}

// aiServicePackages are the client libraries of model providers and the
// frameworks that wrap them, matched as dependency names.
var aiServicePackages = []string{
	"openai", "anthropic", "@anthropic-ai/", "google.golang.org/genai", "generative-ai",
	"@google/genai", "cohere", "mistral", "ollama", "langchain", "llamaindex",
	"huggingface", "replicate", "@ai-sdk/", "together-ai", "groq",
}

func TestNoAIServiceDependency(t *testing.T) {
	gomod, err := os.ReadFile(filepath.Join(repoRoot, "go.mod"))
	if err != nil {
		t.Fatal(err)
	}
	var pkg struct {
		Dependencies    map[string]string `json:"dependencies"`
		DevDependencies map[string]string `json:"devDependencies"`
	}
	raw, err := os.ReadFile(filepath.Join(repoRoot, "web", "package.json"))
	if err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(raw, &pkg); err != nil {
		t.Fatal(err)
	}

	var deps []string
	for _, line := range strings.Split(string(gomod), "\n") {
		if f := strings.Fields(strings.TrimPrefix(strings.TrimSpace(line), "require ")); len(f) >= 2 && strings.Contains(f[0], ".") {
			deps = append(deps, f[0])
		}
	}
	for name := range pkg.Dependencies {
		deps = append(deps, name)
	}
	for name := range pkg.DevDependencies {
		deps = append(deps, name)
	}
	if len(deps) < 10 {
		t.Fatalf("read only %d dependencies; the parser has stopped seeing them", len(deps))
	}

	for _, d := range deps {
		lower := strings.ToLower(d)
		for _, bad := range aiServicePackages {
			if strings.Contains(lower, bad) {
				t.Errorf("dependency %s looks like a model provider's SDK (%q); the AI page says nothing here calls a model", d, bad)
			}
		}
	}
}
