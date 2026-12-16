package goal

import (
	"bytes"
	"fmt"
	"strings"
	"time"

	"gopkg.in/yaml.v3"
)

// The YAML form of goals (#1572): a tree the Human can keep in a file, review
// and load back. Export writes every goal under a root (or every root) with
// its children nested. Import reads the same shape and creates new goals.
// An imported goal always starts as a draft: a file never activates anything,
// so the id and state that export writes are for reading only.
//
//	goals:
//	  - title: Reach 50 paying customers
//	    pack: sales
//	    criteria: metric:paying_customers >= 50
//	    deadline: 2027-03-31
//	    budgetUsd: 200
//	    autonomy: L0
//	    connections: [stripe, gmail]
//	    children:
//	      - title: Publish the pricing page

// MaxImportBytes and MaxImportGoals bound one import.
const (
	MaxImportBytes = 256 << 10
	MaxImportGoals = 500
)

// DateLayout is the deadline format in YAML (a day, in UTC).
const DateLayout = "2006-01-02"

// Node is one goal in the YAML tree.
type Node struct {
	ID       int64 `yaml:"id,omitempty"`
	State    State `yaml:"state,omitempty"`
	Fields   `yaml:",inline"`
	Deadline string `yaml:"deadline,omitempty"`
	Children []Node `yaml:"children,omitempty"`
}

// File is the YAML document.
type File struct {
	Goals []Node `yaml:"goals"`
}

// Tree builds export nodes from a flat list. roots names the goals to start
// from; every descendant found in all comes along.
func Tree(all []Goal, roots []int64) []Node {
	kids := map[int64][]Goal{}
	byID := map[int64]Goal{}
	for _, g := range all {
		byID[g.ID] = g
		if g.ParentID != nil {
			kids[*g.ParentID] = append(kids[*g.ParentID], g)
		}
	}
	var build func(g Goal, depth int) Node
	build = func(g Goal, depth int) Node {
		n := Node{ID: g.ID, State: g.State, Fields: g.Fields}
		n.Fields.Deadline = nil
		if g.Deadline != nil {
			n.Deadline = g.Deadline.UTC().Format(DateLayout)
		}
		if depth < MaxDepth {
			for _, c := range kids[g.ID] {
				n.Children = append(n.Children, build(c, depth+1))
			}
		}
		return n
	}
	var out []Node
	for _, id := range roots {
		if g, ok := byID[id]; ok {
			out = append(out, build(g, 0))
		}
	}
	return out
}

// Marshal renders nodes as the YAML document.
func Marshal(nodes []Node) ([]byte, error) {
	var buf bytes.Buffer
	enc := yaml.NewEncoder(&buf)
	enc.SetIndent(2)
	if nodes == nil {
		nodes = []Node{}
	}
	if err := enc.Encode(File{Goals: nodes}); err != nil {
		return nil, err
	}
	if err := enc.Close(); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

// Parsed is one goal read from YAML, ready to create: Parent is the index in
// the returned slice of its parent, or -1 for a goal at the top of the file.
// Parents always come before their children.
type Parsed struct {
	Fields Fields
	Parent int
}

// Parse reads the YAML document, checks every goal, and flattens the tree in
// creation order. It refuses unknown keys, so a typo is not silently lost.
func Parse(data []byte) ([]Parsed, error) {
	if len(data) > MaxImportBytes {
		return nil, invalid("the file is %d bytes, over the %d-byte limit", len(data), MaxImportBytes)
	}
	dec := yaml.NewDecoder(bytes.NewReader(data))
	dec.KnownFields(true)
	var f File
	if err := dec.Decode(&f); err != nil {
		return nil, invalid("read YAML: %v", err)
	}
	var out []Parsed
	var walk func(n Node, parent, depth int, path string) error
	walk = func(n Node, parent, depth int, path string) error {
		if depth > MaxDepth {
			return invalid("%s: goals nest more than %d levels deep", path, MaxDepth)
		}
		if len(out) >= MaxImportGoals {
			return invalid("more than %d goals in one file", MaxImportGoals)
		}
		fields := n.Fields
		if d := strings.TrimSpace(n.Deadline); d != "" {
			t, err := ParseDeadline(d)
			if err != nil {
				return fmt.Errorf("%s: %w", path, err)
			}
			fields.Deadline = &t
		}
		fields = fields.Normalize()
		if err := fields.Validate(); err != nil {
			return fmt.Errorf("%s: %w", path, err)
		}
		out = append(out, Parsed{Fields: fields, Parent: parent})
		me := len(out) - 1
		for i, c := range n.Children {
			if err := walk(c, me, depth+1, fmt.Sprintf("%s.children[%d]", path, i)); err != nil {
				return err
			}
		}
		return nil
	}
	for i, n := range f.Goals {
		if err := walk(n, -1, 0, fmt.Sprintf("goals[%d]", i)); err != nil {
			return nil, err
		}
	}
	if len(out) == 0 {
		return nil, invalid("the file has no goals")
	}
	return out, nil
}

// ParseDeadline reads a deadline given as a day (2006-01-02) or an RFC 3339
// time.
func ParseDeadline(s string) (time.Time, error) {
	s = strings.TrimSpace(s)
	if t, err := time.Parse(DateLayout, s); err == nil {
		return t.UTC(), nil
	}
	if t, err := time.Parse(time.RFC3339, s); err == nil {
		return t.UTC(), nil
	}
	return time.Time{}, invalid("deadline %q is not a day (YYYY-MM-DD) or an RFC 3339 time", s)
}
