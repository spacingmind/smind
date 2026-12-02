package main

import (
	"reflect"
	"regexp"
	"sort"
	"strings"
	"testing"

	"github.com/spacingmind/smind/internal/plugins"
	"github.com/spacingmind/smind/internal/wsapi"
)

var (
	tickRe  = regexp.MustCompile("`([^`]+)`")
	parenRe = regexp.MustCompile(`\([^)]*\)`)
)

func sortedSet(items []string) string {
	s := append([]string(nil), items...)
	sort.Strings(s)
	return strings.Join(s, ",")
}

// TestDocs_CapabilityTable_MatchesCode keeps the plugin docs' capability table
// and the observable event topics equal to wsapi.PluginCapabilityTable and
// wsapi.PluginEventTopics: a method added to (or dropped from) the code without
// the docs fails here.
func TestDocs_CapabilityTable_MatchesCode(t *testing.T) {
	root := repoRoot(t)
	want := map[string]string{}
	for capName, ms := range wsapi.PluginCapabilityTable {
		var names []string
		for _, m := range ms {
			names = append(names, m.Name)
		}
		want[capName] = sortedSet(names)
	}
	for _, page := range []string{"plugins.md", "plugins-authoring.md"} {
		md := readFile(t, root+"/public-docs/"+page)
		got := map[string]string{}
		h := strings.Index(md, "| Capability | Methods |")
		if h < 0 {
			t.Fatalf("public-docs/%s has no capability table", page)
		}
		for _, line := range strings.Split(md[h:], "\n")[2:] {
			if !strings.HasPrefix(line, "|") {
				break
			}
			cells := strings.SplitN(strings.Trim(line, "| "), "|", 2)
			if len(cells) != 2 {
				continue
			}
			capName := strings.Trim(strings.TrimSpace(cells[0]), "`")
			methods := parenRe.ReplaceAllString(cells[1], "")
			var names []string
			for _, tk := range tickRe.FindAllStringSubmatch(methods, -1) {
				names = append(names, tk[1])
			}
			got[capName] = sortedSet(names)
		}
		for capName, w := range want {
			if got[capName] != w {
				t.Errorf("public-docs/%s: capability %q lists %q, the code has %q", page, capName, got[capName], w)
			}
		}
		for capName := range got {
			if _, ok := want[capName]; !ok {
				t.Errorf("public-docs/%s: table row for %q, which is not in PluginCapabilityTable", page, capName)
			}
		}
	}

	// Event topics: the authoring page lists exactly the code's allowlist
	// between its markers; the plugins page must name every one of them.
	authoring := readFile(t, root+"/public-docs/plugins-authoring.md")
	i := strings.Index(authoring, "<!-- BEGIN EVENT TOPICS -->")
	j := strings.Index(authoring, "<!-- END EVENT TOPICS -->")
	if i < 0 || j < i {
		t.Fatal("plugins-authoring.md lost its EVENT TOPICS markers")
	}
	var docTopics []string
	for _, tk := range tickRe.FindAllStringSubmatch(authoring[i:j], -1) {
		docTopics = append(docTopics, tk[1])
	}
	if sortedSet(docTopics) != sortedSet(wsapi.PluginEventTopics) {
		t.Errorf("plugins-authoring.md event topics %q differ from the code %q", sortedSet(docTopics), sortedSet(wsapi.PluginEventTopics))
	}
	plugins := readFile(t, root+"/public-docs/plugins.md")
	for _, topic := range wsapi.PluginEventTopics {
		if !strings.Contains(plugins, "`"+topic+"`") {
			t.Errorf("public-docs/plugins.md does not name the observable topic %q", topic)
		}
	}
}

// TestDocs_ReleaseNotes_MentionPluginProviderIDs keeps the changelog honest
// about the namespaced provider id and the plugin ids that cannot be used.
func TestDocs_ReleaseNotes_MentionPluginProviderIDs(t *testing.T) {
	md := readFile(t, repoRoot(t)+"/CHANGELOG.md")
	const phrase = "<plugin>/<provider>"
	i := strings.Index(md, phrase)
	if i < 0 {
		t.Fatal("CHANGELOG.md does not mention the <plugin>/<provider> provider id")
	}
	lo, hi := i-800, i+800
	if lo < 0 {
		lo = 0
	}
	if hi > len(md) {
		hi = len(md)
	}
	note := md[lo:hi]
	for _, id := range []string{"smind", "plugin"} {
		if !strings.Contains(note, id) {
			t.Errorf("the <plugin>/<provider> release note does not name reserved plugin id %q", id)
		}
	}
	if !strings.Contains(strings.ToLower(note), "reserved") {
		t.Error("the <plugin>/<provider> release note does not say those plugin ids are reserved")
	}
	if !strings.Contains(strings.ToLower(note), "no shim") {
		t.Error("the <plugin>/<provider> release note does not say there is no shim")
	}
}

// TestDocs_ProviderManifestKeys_MatchCode fails when a JSON key accepted on a
// provider contribution is missing from the authoring table, or when that
// table names a key the structs do not accept.
func TestDocs_ProviderManifestKeys_MatchCode(t *testing.T) {
	code := providerManifestJSONKeys()
	if len(code) < 10 {
		t.Fatalf("reflection found %d provider manifest keys", len(code))
	}
	authoring := readFile(t, repoRoot(t)+"/public-docs/plugins-authoring.md")
	const begin, end = "<!-- BEGIN PROVIDER MANIFEST KEYS -->", "<!-- END PROVIDER MANIFEST KEYS -->"
	i := strings.Index(authoring, begin)
	j := strings.Index(authoring, end)
	if i < 0 || j < i {
		t.Fatal("plugins-authoring.md lost its PROVIDER MANIFEST KEYS markers")
	}
	doc := map[string]bool{}
	for _, line := range strings.Split(authoring[i:j], "\n") {
		line = strings.TrimSpace(line)
		if !strings.HasPrefix(line, "|") {
			continue
		}
		cells := strings.Split(line, "|")
		if len(cells) < 2 {
			continue
		}
		for _, tk := range tickRe.FindAllStringSubmatch(cells[1], -1) {
			doc[tk[1]] = true
		}
	}
	var missing, extra []string
	for k := range code {
		if !doc[k] {
			missing = append(missing, k)
		}
	}
	for k := range doc {
		if !code[k] {
			extra = append(extra, k)
		}
	}
	sort.Strings(missing)
	sort.Strings(extra)
	if len(missing) > 0 || len(extra) > 0 {
		t.Fatalf("provider manifest keys drifted\n missing from the docs: %s\n documented but not accepted: %s", strings.Join(missing, ", "), strings.Join(extra, ", "))
	}
}

// providerManifestJSONKeys is the set of json names on ProviderContribution
// and the structs nested inside it.
func providerManifestJSONKeys() map[string]bool {
	out := map[string]bool{}
	walkProviderJSON(reflect.TypeOf(plugins.ProviderContribution{}), map[reflect.Type]bool{}, out)
	return out
}

func walkProviderJSON(t reflect.Type, seen map[reflect.Type]bool, out map[string]bool) {
	for t.Kind() == reflect.Pointer {
		t = t.Elem()
	}
	if t.Kind() != reflect.Struct || seen[t] {
		return
	}
	seen[t] = true
	for i := 0; i < t.NumField(); i++ {
		f := t.Field(i)
		if f.PkgPath != "" {
			continue
		}
		name, _, _ := strings.Cut(f.Tag.Get("json"), ",")
		if name == "" || name == "-" {
			continue
		}
		out[name] = true
		ft := f.Type
		for ft.Kind() == reflect.Pointer || ft.Kind() == reflect.Slice || ft.Kind() == reflect.Array {
			ft = ft.Elem()
		}
		if ft.Kind() == reflect.Struct && ft.PkgPath() == "github.com/spacingmind/smind/internal/plugins" {
			walkProviderJSON(ft, seen, out)
		}
	}
}
