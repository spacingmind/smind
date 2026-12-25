package inbox

import (
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"regexp"
	"sort"
	"strconv"
	"testing"
)

// webInboxTypes is the web client's list of kinds and groups (#1733). It lives
// here, not in a web test, because CI runs the web suites only when web files
// change: a daemon change that adds a kind must fail in this package.
const webInboxTypes = "../../web/packages/ui/src/lib/inbox-types.ts"

// daemonKinds returns the value of every Kind* string constant of inbox.go.
func daemonKinds(t *testing.T) []string {
	t.Helper()
	file, err := parser.ParseFile(token.NewFileSet(), "inbox.go", nil, 0)
	if err != nil {
		t.Fatalf("parse inbox.go: %v", err)
	}
	var kinds []string
	for _, decl := range file.Decls {
		gen, ok := decl.(*ast.GenDecl)
		if !ok || gen.Tok != token.CONST {
			continue
		}
		for _, spec := range gen.Specs {
			vs := spec.(*ast.ValueSpec)
			for i, name := range vs.Names {
				if len(name.Name) <= len("Kind") || name.Name[:len("Kind")] != "Kind" || i >= len(vs.Values) {
					continue
				}
				lit, ok := vs.Values[i].(*ast.BasicLit)
				if !ok || lit.Kind != token.STRING {
					continue
				}
				v, err := strconv.Unquote(lit.Value)
				if err != nil {
					t.Fatalf("unquote %s: %v", lit.Value, err)
				}
				kinds = append(kinds, v)
			}
		}
	}
	sort.Strings(kinds)
	return kinds
}

// webKinds returns the quoted kinds of the INBOX_KINDS array and the kinds of
// the INBOX_GROUPS rows in inbox-types.ts.
func webKinds(t *testing.T) (union, groups []string) {
	t.Helper()
	raw, err := os.ReadFile(webInboxTypes)
	if err != nil {
		t.Fatalf("read the web inbox kinds (a moved file needs this test updated): %v", err)
	}
	src := string(raw)
	arr := regexp.MustCompile(`(?s)export const INBOX_KINDS = \[(.*?)\] as const;`).FindStringSubmatch(src)
	if arr == nil {
		t.Fatalf("INBOX_KINDS array not found in %s", webInboxTypes)
	}
	for _, m := range regexp.MustCompile(`"([a-z_]+)"`).FindAllStringSubmatch(arr[1], -1) {
		union = append(union, m[1])
	}
	grp := regexp.MustCompile(`(?s)export const INBOX_GROUPS[^=]*= \[(.*?)\n\];`).FindStringSubmatch(src)
	if grp == nil {
		t.Fatalf("INBOX_GROUPS list not found in %s", webInboxTypes)
	}
	for _, m := range regexp.MustCompile(`kind: "([a-z_]+)"`).FindAllStringSubmatch(grp[1], -1) {
		groups = append(groups, m[1])
	}
	sort.Strings(union)
	sort.Strings(groups)
	return union, groups
}

func setDiff(want, have []string) (missing, extra []string) {
	in := func(list []string, s string) bool {
		for _, x := range list {
			if x == s {
				return true
			}
		}
		return false
	}
	for _, w := range want {
		if !in(have, w) {
			missing = append(missing, w)
		}
	}
	for _, h := range have {
		if !in(want, h) {
			extra = append(extra, h)
		}
	}
	return missing, extra
}

// TestKinds_WebClientListsEveryDaemonKind fails when the daemon gains a kind
// the web Inbox has no group for. An item whose kind the web does not list is
// still counted by the badge (inbox.count ignores the kind), so the user would
// see a number and an empty page (#1733).
func TestKinds_WebClientListsEveryDaemonKind(t *testing.T) {
	daemon := daemonKinds(t)
	if len(daemon) < 10 {
		t.Fatalf("found only %d Kind constants in inbox.go (%v); the parser lost some", len(daemon), daemon)
	}
	union, groups := webKinds(t)

	if missing, extra := setDiff(daemon, union); len(missing) > 0 || len(extra) > 0 {
		t.Errorf("INBOX_KINDS in %s is out of step with the Kind constants of inbox.go: add %v, remove %v", webInboxTypes, missing, extra)
	}
	if missing, extra := setDiff(daemon, groups); len(missing) > 0 || len(extra) > 0 {
		t.Errorf("INBOX_GROUPS in %s is out of step with the Kind constants of inbox.go: add a group for %v, remove %v", webInboxTypes, missing, extra)
	}
}
