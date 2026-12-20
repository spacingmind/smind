package main

import (
	"reflect"
	"testing"
)

var graph = []Pkg{
	{Dir: "internal/store"},
	{Dir: "internal/runs", Imports: []string{"internal/store"}},
	{Dir: "internal/wsapi", Imports: []string{"internal/runs"}},
	{Dir: "cmd/smind", Imports: []string{"internal/wsapi"}},
	{Dir: "internal/unrelated"},
	{Dir: "internal/testsonly", TestImports: []string{"internal/store"}},
	{Dir: "internal/testsonlydep", Imports: []string{"internal/testsonly"}},
}

func TestSelect_GoChange_IncludesReverseDeps(t *testing.T) {
	s := Select([]string{"internal/store/db.go"}, graph, true)
	want := []string{"./cmd/smind", "./internal/crash", "./internal/fsutil", "./internal/gate", "./internal/gitsafe", "./internal/hygiene", "./internal/learning/probe/sandbox", "./internal/runs", "./internal/store", "./internal/testsonly", "./internal/testutil", "./internal/wsapi", "./scripts/ciselect"}
	if s.GoMode != "packages" || !reflect.DeepEqual(s.GoPackages, want) {
		t.Fatalf("got %s %v, want packages %v", s.GoMode, s.GoPackages, want)
	}
	if s.WebMode != "none" || !s.Misc {
		t.Fatalf("web=%s misc=%v", s.WebMode, s.Misc)
	}
}

func TestSelect_TestdataMapsToOwningPackage(t *testing.T) {
	s := Select([]string{"internal/runs/testdata/x.json"}, graph, true)
	if s.GoMode != "packages" || s.GoPackages[0] != "./cmd/smind" && s.GoPackages[0] != "./internal/runs" {
		t.Fatalf("got %s %v", s.GoMode, s.GoPackages)
	}
}

func TestSelect_SharedInput_FallsBackToFull(t *testing.T) {
	for _, f := range []string{"go.mod", "go.sum", "Taskfile.yml", ".github/workflows/ci.yml", "internal/testutil/home.go", "web/bun.lock", "web/packages/ui/package.json", "web/packages/ui/src/test/setup.ts"} {
		s := Select([]string{f}, graph, true)
		goFull := s.GoMode == "full"
		webFull := s.WebMode == "full"
		if !goFull && !webFull {
			t.Errorf("%s: go=%s web=%s, want a full fallback", f, s.GoMode, s.WebMode)
		}
	}
	s := Select([]string{"go.mod"}, graph, true)
	if s.GoMode != "full" {
		t.Errorf("go.mod: go=%s", s.GoMode)
	}
	s = Select([]string{"Taskfile.yml"}, graph, true)
	if s.GoMode != "full" || s.WebMode != "full" {
		t.Errorf("Taskfile.yml: go=%s web=%s", s.GoMode, s.WebMode)
	}
}

func TestSelect_DocsOnly_RunsNothing(t *testing.T) {
	s := Select([]string{"docs/testing.md", "README.md", ".github/ISSUE_TEMPLATE/bug.yml"}, graph, true)
	if !s.DocsOnly || s.GoMode != "none" || s.WebMode != "none" || s.Misc {
		t.Fatalf("%+v", s)
	}
}

func TestSelect_WebOnly_SkipsGo(t *testing.T) {
	s := Select([]string{"web/packages/ui/src/components/a.tsx"}, graph, true)
	if s.GoMode != "none" || s.WebMode != "changed" {
		t.Fatalf("%+v", s)
	}
}

func TestSelect_NoBase_RunsEverything(t *testing.T) {
	s := Select(nil, graph, false)
	if s.GoMode != "full" || s.WebMode != "full" || !s.Misc {
		t.Fatalf("%+v", s)
	}
}

func TestSelect_UnknownPath_FallsBackToFull(t *testing.T) {
	s := Select([]string{"Dockerfile"}, graph, true)
	if s.GoMode != "full" || s.WebMode != "full" {
		t.Fatalf("%+v", s)
	}
}

func TestSelect_ExternalInputs(t *testing.T) {
	for _, tc := range []struct {
		files []string
		want  []string
	}{
		{[]string{"internal/runs/a.go", "public-docs/hosts.md"}, []string{"./internal/runs", "./internal/wsapi"}},
		{[]string{"public-docs/providers.md"}, []string{"./internal/providers"}},
		{[]string{"public-docs/browser.md"}, []string{"./internal/providers"}},
		{[]string{"public-docs/permission-policy.md"}, []string{"./internal/permpolicy"}},
		{[]string{"public-docs/hosts.md"}, []string{"./cmd/smind", "./internal/hygiene"}},
		{[]string{"CHANGELOG.md"}, nil},
		{[]string{".release-please-manifest.json"}, nil},
		{[]string{"release-please-config.json"}, nil},
		{[]string{"desktop/package.json", "desktop/src-tauri/tauri.conf.json", "desktop/src-tauri/Cargo.toml", "desktop/daemon-client/Cargo.toml", "desktop/src-tauri/Cargo.lock", "desktop/daemon-client/Cargo.lock"}, nil},
	} {
		s := Select(tc.files, graph, true)
		mode := "none"
		if tc.want != nil {
			mode = "packages"
		}
		if s.GoMode != mode || s.WebMode != "none" || !s.Misc || s.DocsOnly {
			t.Errorf("%v: %+v", tc.files, s)
		}
		for _, p := range tc.want {
			if !containsStr(s.GoPackages, p) {
				t.Errorf("%v missing %s", tc.files, p)
			}
		}
	}
}

func TestSelect_PluginExamplesImportGraph(t *testing.T) {
	t.Chdir("../..")
	pkgs, err := loadPkgs()
	if err != nil {
		t.Fatal(err)
	}
	s := Select([]string{"plugin-examples/engineering/skills/plan/SKILL.md"}, pkgs, true)
	if s.GoMode != "packages" || s.WebMode != "none" || !s.Misc {
		t.Fatalf("%+v", s)
	}
	for _, p := range []string{"./plugin-examples", "./internal/plugins", "./internal/wsapi", "./cmd/smind"} {
		if !containsStr(s.GoPackages, p) {
			t.Errorf("missing %s", p)
		}
	}
}

func TestSelect_TestImportersAreNotTransitive(t *testing.T) {
	s := Select([]string{"internal/store/a.go"}, graph, true)
	for _, p := range s.GoPackages {
		if p == "./internal/testsonlydep" {
			t.Fatalf("a package that only imports a test importer must not be selected: %v", s.GoPackages)
		}
	}
}

func TestSelect_AnyGoChange_IncludesRepoWideGuards(t *testing.T) {
	s := Select([]string{"internal/unrelated/x.go"}, graph, true)
	if s.GoMode != "packages" {
		t.Fatalf("got %s, want packages", s.GoMode)
	}
	for _, g := range repoWideGuardPackages {
		if !containsStr(s.GoPackages, g) {
			t.Errorf("guard package %s missing from selection: %v", g, s.GoPackages)
		}
	}
}

func TestSelect_GuardPackageList_ContainsKnownGuards(t *testing.T) {
	known := []string{"./internal/gitsafe", "./internal/testutil", "./internal/hygiene"}
	for _, k := range known {
		if !containsStr(repoWideGuardPackages, k) {
			t.Errorf("known guard package %s missing from repoWideGuardPackages", k)
		}
	}
}

func containsStr(list []string, v string) bool {
	for _, s := range list {
		if s == v {
			return true
		}
	}
	return false
}
