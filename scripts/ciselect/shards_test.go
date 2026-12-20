package main

import (
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"gopkg.in/yaml.v3"
)

// Check the actual workflow against every top-level test, including files
// excluded by this machine's build tags. Go runs subtests with their parent.
func TestGoShardCoverage(t *testing.T) {
	t.Chdir("../..")
	data, err := os.ReadFile(".github/workflows/ci.yml")
	if err != nil {
		t.Fatal(err)
	}
	var workflow struct {
		Jobs struct {
			Go struct {
				Strategy struct {
					Matrix struct {
						Include []struct{ Packages, Pattern string }
					}
				}
			}
		}
	}
	if err := yaml.Unmarshal(data, &workflow); err != nil {
		t.Fatal(err)
	}
	buckets := map[string][]*regexp.Regexp{}
	for _, shard := range workflow.Jobs.Go.Strategy.Matrix.Include {
		buckets[shard.Packages] = append(buckets[shard.Packages], regexp.MustCompile(shard.Pattern))
	}
	for _, pkg := range []string{"./internal/wsapi", "./internal/runs", "./cmd/smind"} {
		patterns := buckets[pkg]
		counts := make([]int, len(patterns))
		files, err := filepath.Glob(filepath.Join(pkg, "*_test.go"))
		if err != nil {
			t.Fatal(err)
		}
		for _, file := range files {
			f, err := parser.ParseFile(token.NewFileSet(), file, nil, parser.SkipObjectResolution)
			if err != nil {
				t.Fatal(err)
			}
			for _, decl := range f.Decls {
				fn, ok := decl.(*ast.FuncDecl)
				if !ok || fn.Recv != nil {
					continue
				}
				name := fn.Name.Name
				if !strings.HasPrefix(name, "Test") && !strings.HasPrefix(name, "Fuzz") && !strings.HasPrefix(name, "Example") {
					continue
				}
				matches := 0
				for i, re := range patterns {
					if re.MatchString(name) {
						matches++
						counts[i]++
					}
				}
				if matches != 1 {
					t.Errorf("%s: %s matched %d shards", pkg, name, matches)
				}
			}
		}
		t.Logf("%s: %v", pkg, counts)
		for _, n := range counts {
			if n == 0 {
				t.Errorf("%s has empty shard", pkg)
			}
		}
	}
}
