package fasttools

import (
	"errors"
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"regexp"
	"strings"
)

// Entry is one symbol of an outline.
type Entry struct {
	Line    int    `json:"line"`
	EndLine int    `json:"endLine,omitempty"`
	Kind    string `json:"kind"`
	Name    string `json:"name"`
}

// Outline is one file's symbols.
type Outline struct {
	Path      string  `json:"path"`
	Entries   []Entry `json:"entries,omitempty"`
	Truncated bool    `json:"truncated,omitempty"`
	Error     string  `json:"error,omitempty"`
}

// Outlines returns the outline of up to MaxQueries files, in order. A file
// that cannot be outlined carries Error; the others still come back.
func (t *Tools) Outlines(paths []string) ([]Outline, error) {
	if len(paths) == 0 {
		return nil, errors.New("fast_outline: at least one path is required")
	}
	if len(paths) > MaxQueries {
		return nil, fmt.Errorf("fast_outline: at most %d paths per call, got %d", MaxQueries, len(paths))
	}
	b := &budget{left: MaxTotalBytes}
	out := make([]Outline, 0, len(paths))
	for _, p := range paths {
		o := Outline{Path: p}
		if err := t.outline(p, &o, b); err != nil {
			o.Error = err.Error()
		}
		out = append(out, o)
	}
	return out, nil
}

func (t *Tools) outline(p string, o *Outline, b *budget) error {
	abs, data, err := t.readFile(p)
	if err != nil {
		return err
	}
	o.Path = t.rel(abs)
	var entries []Entry
	if strings.EqualFold(filepath.Ext(abs), ".go") {
		entries, err = goOutline(data)
		if err != nil {
			return err
		}
	} else {
		pats, ok := outlinePatterns[strings.ToLower(filepath.Ext(abs))]
		if !ok {
			return fmt.Errorf("no outline for %s files; use fast_slice", filepath.Ext(abs))
		}
		entries = lineOutline(data, pats)
	}
	for _, e := range entries {
		n := len(e.Name) + len(e.Kind) + 24
		if len(o.Entries) >= MaxOutlineEntries || !b.take(n) {
			o.Truncated = true
			break
		}
		o.Entries = append(o.Entries, e)
	}
	return nil
}

// readFile resolves p inside the root, checks it with the policy and reads
// it, refusing a directory, a file over MaxFileBytes and a binary file.
func (t *Tools) readFile(p string) (string, []byte, error) {
	if strings.TrimSpace(p) == "" {
		return "", nil, errors.New("path is required")
	}
	abs, err := t.resolve(p)
	if err != nil {
		return "", nil, err
	}
	fi, err := os.Stat(abs)
	if err != nil {
		return "", nil, err
	}
	if fi.IsDir() {
		return "", nil, errors.New("path is a directory")
	}
	if fi.Size() > MaxFileBytes {
		return "", nil, fmt.Errorf("file is %d bytes, over the %d byte cap", fi.Size(), MaxFileBytes)
	}
	data, ok := readText(abs)
	if !ok {
		return "", nil, errors.New("not a text file")
	}
	return abs, data, nil
}

// goOutline lists a Go file's top-level declarations with their line spans.
func goOutline(src []byte) ([]Entry, error) {
	fset := token.NewFileSet()
	f, err := parser.ParseFile(fset, "", src, parser.SkipObjectResolution)
	if err != nil && f == nil {
		return nil, err
	}
	span := func(n ast.Node) (int, int) {
		return fset.Position(n.Pos()).Line, fset.Position(n.End()).Line
	}
	var out []Entry
	for _, d := range f.Decls {
		switch d := d.(type) {
		case *ast.FuncDecl:
			name, kind := d.Name.Name, "func"
			if d.Recv != nil && len(d.Recv.List) > 0 {
				kind = "method"
				name = recvName(d.Recv.List[0].Type) + "." + name
			}
			s, e := span(d)
			out = append(out, Entry{Line: s, EndLine: e, Kind: kind, Name: name})
		case *ast.GenDecl:
			for _, spec := range d.Specs {
				switch sp := spec.(type) {
				case *ast.TypeSpec:
					kind := "type"
					switch sp.Type.(type) {
					case *ast.StructType:
						kind = "struct"
					case *ast.InterfaceType:
						kind = "interface"
					}
					s, e := span(sp)
					out = append(out, Entry{Line: s, EndLine: e, Kind: kind, Name: sp.Name.Name})
				case *ast.ValueSpec:
					kind := "var"
					if d.Tok == token.CONST {
						kind = "const"
					}
					for _, n := range sp.Names {
						if n.Name == "_" {
							continue
						}
						s, e := span(sp)
						out = append(out, Entry{Line: s, EndLine: e, Kind: kind, Name: n.Name})
					}
				}
			}
		}
	}
	return out, nil
}

func recvName(e ast.Expr) string {
	switch x := e.(type) {
	case *ast.StarExpr:
		return "*" + recvName(x.X)
	case *ast.Ident:
		return x.Name
	case *ast.IndexExpr:
		return recvName(x.X)
	case *ast.IndexListExpr:
		return recvName(x.X)
	}
	return "?"
}

// linePattern finds a symbol on one line: the regexp's group Group is its name.
type linePattern struct {
	kind  string
	re    *regexp.Regexp
	group int
}

func lp(kind, expr string, group int) linePattern {
	return linePattern{kind: kind, re: regexp.MustCompile(expr), group: group}
}

var jsPatterns = []linePattern{
	lp("function", `^\s*(?:export\s+)?(?:default\s+)?(?:async\s+)?function\s*\*?\s*([A-Za-z_$][\w$]*)`, 1),
	lp("class", `^\s*(?:export\s+)?(?:default\s+)?(?:abstract\s+)?class\s+([A-Za-z_$][\w$]*)`, 1),
	lp("interface", `^\s*(?:export\s+)?(?:declare\s+)?interface\s+([A-Za-z_$][\w$]*)`, 1),
	lp("type", `^\s*(?:export\s+)?(?:declare\s+)?type\s+([A-Za-z_$][\w$]*)\s*(?:<[^=]*>)?\s*=`, 1),
	lp("enum", `^\s*(?:export\s+)?(?:const\s+)?enum\s+([A-Za-z_$][\w$]*)`, 1),
	lp("function", `^\s*(?:export\s+)?(?:const|let)\s+([A-Za-z_$][\w$]*)\s*(?::[^=]+)?=\s*(?:async\s*)?(?:\([^)]*\)|[A-Za-z_$][\w$]*)\s*(?::[^=]+)?=>`, 1),
}

// outlinePatterns are the line-based outlines by extension (Go has its own
// parser-based outline).
var outlinePatterns = map[string][]linePattern{
	".py": {
		lp("class", `^\s*class\s+([A-Za-z_]\w*)`, 1),
		lp("def", `^\s*(?:async\s+)?def\s+([A-Za-z_]\w*)`, 1),
	},
	".js": jsPatterns, ".jsx": jsPatterns, ".mjs": jsPatterns, ".cjs": jsPatterns,
	".ts": jsPatterns, ".tsx": jsPatterns, ".mts": jsPatterns, ".cts": jsPatterns,
	".rs": {
		lp("fn", `^\s*(?:pub(?:\([^)]*\))?\s+)?(?:async\s+)?(?:unsafe\s+)?fn\s+([A-Za-z_]\w*)`, 1),
		lp("struct", `^\s*(?:pub(?:\([^)]*\))?\s+)?struct\s+([A-Za-z_]\w*)`, 1),
		lp("enum", `^\s*(?:pub(?:\([^)]*\))?\s+)?enum\s+([A-Za-z_]\w*)`, 1),
		lp("trait", `^\s*(?:pub(?:\([^)]*\))?\s+)?trait\s+([A-Za-z_]\w*)`, 1),
		lp("impl", `^\s*impl(?:<[^>]*>)?\s+([A-Za-z_][\w:<>, ]*)`, 1),
	},
	".swift": {
		lp("type", `^\s*(?:(?:public|private|internal|fileprivate|open|final)\s+)*(?:class|struct|enum|protocol|actor|extension)\s+([A-Za-z_]\w*)`, 1),
		lp("func", `^\s*(?:(?:public|private|internal|fileprivate|open|static|override|final|@\w+)\s+)*func\s+([A-Za-z_]\w*)`, 1),
	},
	".kt": {
		lp("type", `^\s*(?:(?:public|private|internal|data|sealed|open|abstract|enum)\s+)*(?:class|interface|object)\s+([A-Za-z_]\w*)`, 1),
		lp("fun", `^\s*(?:(?:public|private|internal|override|suspend|inline|open)\s+)*fun\s+(?:<[^>]*>\s*)?(?:[\w.]+\.)?([A-Za-z_]\w*)`, 1),
	},
	".java": {
		lp("type", `^\s*(?:(?:public|private|protected|static|final|abstract|sealed)\s+)*(?:class|interface|enum|record)\s+([A-Za-z_]\w*)`, 1),
	},
	".md": {
		lp("heading", `^#{1,6}\s+(.+?)\s*#*\s*$`, 1),
	},
	".sh": {
		lp("function", `^\s*(?:function\s+)?([A-Za-z_][\w-]*)\s*\(\)\s*\{?`, 1),
	},
}

func lineOutline(data []byte, pats []linePattern) []Entry {
	var out []Entry
	inFence := false
	for i, line := range strings.Split(string(data), "\n") {
		if strings.HasPrefix(strings.TrimSpace(line), "```") {
			inFence = !inFence
		}
		for _, p := range pats {
			if p.kind == "heading" && inFence {
				continue
			}
			if m := p.re.FindStringSubmatch(line); m != nil {
				out = append(out, Entry{Line: i + 1, Kind: p.kind, Name: strings.TrimSpace(cut(m[p.group], 120))})
				break
			}
		}
	}
	return out
}
