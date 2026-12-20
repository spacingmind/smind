package main

import (
	"bufio"
	"flag"
	"fmt"
	"os"
	"os/exec"
	"strings"
)

const modulePath = "github.com/spacingmind/smind"

// -find omits Imports, TestImports and XTestImports. Load them with the
// network disabled: only module-local edges matter, so -e tolerates absent deps.
func loadPkgs() ([]Pkg, error) {
	cmd := exec.Command("go", "list", "-mod=readonly", "-e", "-test=false", "-f",
		"{{.ImportPath}}|{{join .Imports \",\"}}|{{join .TestImports \",\"}}|{{join .XTestImports \",\"}}", "./...")
	cmd.Env = append(os.Environ(), "GOPROXY=off")
	out, err := cmd.Output()
	if err != nil {
		return nil, err
	}
	rel := func(imp string) (string, bool) {
		switch {
		case imp == modulePath:
			return ".", true
		case strings.HasPrefix(imp, modulePath+"/"):
			return strings.TrimPrefix(imp, modulePath+"/"), true
		}
		return "", false
	}
	var pkgs []Pkg
	sc := bufio.NewScanner(strings.NewReader(string(out)))
	sc.Buffer(make([]byte, 1<<20), 1<<20)
	for sc.Scan() {
		parts := strings.Split(sc.Text(), "|")
		if len(parts) != 4 {
			continue
		}
		dir, ok := rel(parts[0])
		if !ok {
			continue
		}
		p := Pkg{Dir: dir}
		for _, imp := range strings.Split(parts[1], ",") {
			if d, ok := rel(imp); ok {
				p.Imports = append(p.Imports, d)
			}
		}
		for _, imp := range strings.Split(parts[2]+","+parts[3], ",") {
			if d, ok := rel(imp); ok {
				p.TestImports = append(p.TestImports, d)
			}
		}
		pkgs = append(pkgs, p)
	}
	return pkgs, sc.Err()
}

func changedFiles(base string) ([]string, error) {
	out, err := exec.Command("git", "diff", "--name-only", base+"...HEAD").Output()
	if err != nil {
		return nil, err
	}
	var files []string
	for _, l := range strings.Split(strings.TrimSpace(string(out)), "\n") {
		if l != "" {
			files = append(files, l)
		}
	}
	return files, nil
}

func main() {
	base := flag.String("base", "", "merge base / base sha to diff against (empty or unusable: run everything)")
	summary := flag.String("summary", "", "append a markdown summary to this file ($GITHUB_STEP_SUMMARY)")
	flag.Parse()

	var sel Selection
	var files []string
	var pkgs []Pkg
	hasBase := *base != ""
	if hasBase {
		var err error
		if files, err = changedFiles(*base); err != nil {
			fmt.Fprintln(os.Stderr, "ciselect: cannot diff against", *base, "- running everything:", err)
			hasBase = false
		}
	}
	if hasBase {
		var err error
		if pkgs, err = loadPkgs(); err != nil {
			fmt.Fprintln(os.Stderr, "ciselect: cannot load the Go graph - running everything:", err)
			hasBase = false
		}
	}
	sel = Select(files, pkgs, hasBase)

	fmt.Printf("go=%s\n", sel.GoMode)
	fmt.Printf("go_packages=%s\n", strings.Join(sel.GoPackages, " "))
	fmt.Printf("web=%s\n", sel.WebMode)
	fmt.Printf("misc=%t\n", sel.Misc)
	fmt.Printf("docs_only=%t\n", sel.DocsOnly)

	if *summary != "" {
		f, err := os.OpenFile(*summary, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o644)
		if err == nil {
			defer f.Close()
			fmt.Fprintf(f, "### Affected-only selection\n\n- go: **%s**\n- web: **%s**\n- misc: **%t**\n- docs only: %t\n",
				sel.GoMode, sel.WebMode, sel.Misc, sel.DocsOnly)
			if len(sel.GoPackages) > 0 {
				fmt.Fprintf(f, "\nGo packages (%d):\n\n", len(sel.GoPackages))
				for _, p := range sel.GoPackages {
					fmt.Fprintf(f, "- `%s`\n", p)
				}
			}
			for _, r := range sel.Reasons {
				fmt.Fprintf(f, "- reason: %s\n", r)
			}
			fmt.Fprintf(f, "\nChanged files: %d\n", len(files))
		}
	}
}
