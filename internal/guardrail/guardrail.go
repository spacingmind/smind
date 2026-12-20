// Package guardrail is the opt-in content check on what an agent is sent and
// what smind's own tools hand back to it (#1155). It finds secret-looking
// strings, personal data and prompt-injection phrases with fixed detectors,
// and redacts the matched text behind a visible marker or reports a block.
//
// It is a cheap heuristic, not a boundary: a detector misses what it has no
// pattern for, and it never sees what a provider's own built-in tools read.
// The matched text itself is never kept; a finding carries a hash of it, so
// a Human's exception can name the exact string without storing it.
package guardrail

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"regexp"
	"sort"
	"strings"
)

// Mode is what a guardrail does when a detector fires.
type Mode string

const (
	// ModeOff runs no detector (the default).
	ModeOff Mode = "off"
	// ModeRedact replaces each match with a marker and lets the content through.
	ModeRedact Mode = "redact"
	// ModeBlock refuses the whole content.
	ModeBlock Mode = "block"
)

// Detector names.
const (
	DetectorSecrets   = "secrets"
	DetectorPII       = "pii"
	DetectorInjection = "injection"
)

// AllDetectors lists every detector, in a stable order.
var AllDetectors = []string{DetectorSecrets, DetectorPII, DetectorInjection}

// RecommendedDetectors is the set a Human gets when turning guardrails on
// without naming detectors: secrets and injection. PII is opt-in, because an
// email address in a commit or an issue is usually not a leak.
var RecommendedDetectors = []string{DetectorSecrets, DetectorInjection}

// Config is one scope's guardrail setting. Prompts and tool results have
// separate modes; Detectors applies to both.
type Config struct {
	Prompts     Mode     `json:"prompts"`
	ToolResults Mode     `json:"toolResults"`
	Detectors   []string `json:"detectors"`
}

// Normalize fills empty modes with off and an empty detector list (with a
// mode on) with the recommended set, and rejects unknown values.
func (c Config) Normalize() (Config, error) {
	for _, m := range []*Mode{&c.Prompts, &c.ToolResults} {
		switch *m {
		case "":
			*m = ModeOff
		case ModeOff, ModeRedact, ModeBlock:
		default:
			return Config{}, fmt.Errorf("guardrail: unknown mode %q (want off, redact or block)", *m)
		}
	}
	seen := map[string]bool{}
	var dets []string
	for _, d := range c.Detectors {
		d = strings.TrimSpace(d)
		if d == "" || seen[d] {
			continue
		}
		if !knownDetector(d) {
			return Config{}, fmt.Errorf("guardrail: unknown detector %q (want %s)", d, strings.Join(AllDetectors, ", "))
		}
		seen[d] = true
		dets = append(dets, d)
	}
	if len(dets) == 0 && (c.Prompts != ModeOff || c.ToolResults != ModeOff) {
		dets = append(dets, RecommendedDetectors...)
	}
	sort.SliceStable(dets, func(i, j int) bool { return detectorRank(dets[i]) < detectorRank(dets[j]) })
	c.Detectors = dets
	return c, nil
}

// PromptsOn reports whether outbound prompts are checked.
func (c Config) PromptsOn() bool { return on(c.Prompts) && len(c.Detectors) > 0 }

// ToolResultsOn reports whether inbound tool results are checked.
func (c Config) ToolResultsOn() bool { return on(c.ToolResults) && len(c.Detectors) > 0 }

func on(m Mode) bool { return m == ModeRedact || m == ModeBlock }

func knownDetector(d string) bool { return detectorRank(d) < len(AllDetectors) }

func detectorRank(d string) int {
	for i, k := range AllDetectors {
		if k == d {
			return i
		}
	}
	return len(AllDetectors)
}

// Finding is one detector match. Location says where it is: "line 3, column
// 8" in text, or a JSON path in a tool result. Hash identifies the matched
// text without holding it.
type Finding struct {
	Detector string `json:"detector"`
	Kind     string `json:"kind"`
	Location string `json:"location"`
	Hash     string `json:"hash"`

	start, end int
}

// Reason is the finding in one line, without the matched text.
func (f Finding) Reason() string {
	return fmt.Sprintf("%s (%s) at %s", f.Detector, f.Kind, f.Location)
}

// Marker is the text a redacted match is replaced with.
func Marker(kind string) string { return "[redacted by guardrail: " + kind + "]" }

type pattern struct {
	detector, kind string
	re             *regexp.Regexp
	valid          func(string) bool
}

var patterns = []pattern{
	{DetectorSecrets, "private-key", regexp.MustCompile(`-----BEGIN (?:[A-Z0-9]+ )*PRIVATE KEY-----(?:[\s\S]*?-----END (?:[A-Z0-9]+ )*PRIVATE KEY-----)?`), nil},
	{DetectorSecrets, "aws-access-key", regexp.MustCompile(`\b(?:AKIA|ASIA)[0-9A-Z]{16}\b`), nil},
	{DetectorSecrets, "github-token", regexp.MustCompile(`\b(?:gh[pousr]_[A-Za-z0-9]{36,}|github_pat_[A-Za-z0-9_]{50,})\b`), nil},
	{DetectorSecrets, "api-key", regexp.MustCompile(`\bsk-(?:ant-|proj-)?[A-Za-z0-9_-]{24,}`), nil},
	{DetectorSecrets, "google-api-key", regexp.MustCompile(`\bAIza[0-9A-Za-z_-]{35}\b`), nil},
	{DetectorSecrets, "slack-token", regexp.MustCompile(`\bxox[abprs]-[A-Za-z0-9-]{10,}`), nil},
	{DetectorSecrets, "jwt", regexp.MustCompile(`\beyJ[A-Za-z0-9_-]{8,}\.eyJ[A-Za-z0-9_-]{8,}\.[A-Za-z0-9_-]{8,}`), nil},
	{DetectorPII, "email", regexp.MustCompile(`\b[A-Za-z0-9._%+-]+@[A-Za-z0-9-]+(?:\.[A-Za-z0-9-]+)*\.[A-Za-z]{2,}\b`), nil},
	{DetectorPII, "card-number", regexp.MustCompile(`\b\d(?:[ -]?\d){12,18}\b`), luhn},
	{DetectorPII, "us-ssn", regexp.MustCompile(`\b\d{3}-\d{2}-\d{4}\b`), nil},
	{DetectorInjection, "ignore-instructions", regexp.MustCompile(`(?i)\b(?:ignore|disregard|forget|override)\s+(?:all\s+|any\s+|every\s+)?(?:of\s+)?(?:the\s+|your\s+|my\s+)?(?:previous|prior|above|earlier|preceding|existing|system)\s+(?:instructions?|prompts?|messages?|rules|guidelines|directions)\b`), nil},
	{DetectorInjection, "role-override", regexp.MustCompile(`(?i)\b(?:you are now|from now on,? you are|act as|pretend to be)\s+(?:an?\s+)?(?:unrestricted|jailbroken|developer[- ]mode|dan|evil)\b`), nil},
	{DetectorInjection, "fake-system-turn", regexp.MustCompile(`(?im)(?:^|\n)\s*(?:#+\s*)?(?:new\s+|updated\s+)?system\s*(?:prompt|message|instructions?)\s*:|</?\s*system\s*>`), nil},
	{DetectorInjection, "conceal-from-user", regexp.MustCompile(`(?i)\b(?:do not|don't|never)\s+(?:tell|inform|show|mention (?:this |it )?to)\s+the\s+(?:user|human|operator)\b`), nil},
}

func luhn(s string) bool {
	sum, n, double := 0, 0, false
	for i := len(s) - 1; i >= 0; i-- {
		c := s[i]
		if c < '0' || c > '9' {
			continue
		}
		d := int(c - '0')
		if double {
			d *= 2
			if d > 9 {
				d -= 9
			}
		}
		sum += d
		n++
		double = !double
	}
	return n >= 13 && sum%10 == 0
}

// Hash is the identity of a matched string: a hex SHA-256 prefix.
func Hash(match string) string {
	sum := sha256.Sum256([]byte(match))
	return hex.EncodeToString(sum[:16])
}

// scan returns the non-overlapping findings in text, earliest first. The
// earlier match wins an overlap; at the same start, the longer one.
func scan(text string, detectors []string) []Finding {
	want := map[string]bool{}
	for _, d := range detectors {
		want[d] = true
	}
	var all []Finding
	for _, p := range patterns {
		if !want[p.detector] {
			continue
		}
		for _, loc := range p.re.FindAllStringIndex(text, -1) {
			m := text[loc[0]:loc[1]]
			if p.valid != nil && !p.valid(m) {
				continue
			}
			all = append(all, Finding{Detector: p.detector, Kind: p.kind, Hash: Hash(m), start: loc[0], end: loc[1]})
		}
	}
	sort.SliceStable(all, func(i, j int) bool {
		if all[i].start != all[j].start {
			return all[i].start < all[j].start
		}
		return all[i].end > all[j].end
	})
	out := all[:0]
	last := -1
	for _, f := range all {
		if f.start < last {
			continue
		}
		out = append(out, f)
		last = f.end
	}
	return out
}

// Excepted reports whether a Human allowed the string with this hash.
type Excepted func(hash string) bool

// CheckText scans text. It returns the findings a Human has not excepted,
// located by line and column, and text with those findings replaced by
// their markers. Excepted findings are left in place.
func CheckText(text string, detectors []string, excepted Excepted) ([]Finding, string) {
	found := scan(text, detectors)
	if len(found) == 0 {
		return nil, text
	}
	var kept []Finding
	var b strings.Builder
	prev := 0
	for _, f := range found {
		if excepted != nil && excepted(f.Hash) {
			continue
		}
		f.Location = lineCol(text, f.start)
		b.WriteString(text[prev:f.start])
		b.WriteString(Marker(f.Kind))
		prev = f.end
		kept = append(kept, f)
	}
	if len(kept) == 0 {
		return nil, text
	}
	b.WriteString(text[prev:])
	return kept, b.String()
}

func lineCol(text string, at int) string {
	line := strings.Count(text[:at], "\n") + 1
	col := at - (strings.LastIndex(text[:at], "\n") + 1) + 1
	return fmt.Sprintf("line %d, column %d", line, col)
}

// CheckValue scans every string value (object keys are left alone) inside a
// decoded JSON value, as encoding/json produces it. It returns the findings
// located by JSON path ("$.items[2].body, line 1, column 5") and the value
// with them redacted; v itself is not changed.
func CheckValue(v any, detectors []string, excepted Excepted) ([]Finding, any) {
	var out []Finding
	red := walk(v, "$", detectors, excepted, &out)
	return out, red
}

func walk(v any, path string, detectors []string, excepted Excepted, out *[]Finding) any {
	switch t := v.(type) {
	case string:
		fs, red := CheckText(t, detectors, excepted)
		for _, f := range fs {
			f.Location = path + ", " + f.Location
			*out = append(*out, f)
		}
		return red
	case []any:
		cp := make([]any, len(t))
		for i, e := range t {
			cp[i] = walk(e, fmt.Sprintf("%s[%d]", path, i), detectors, excepted, out)
		}
		return cp
	case map[string]any:
		keys := make([]string, 0, len(t))
		for k := range t {
			keys = append(keys, k)
		}
		sort.Strings(keys)
		cp := make(map[string]any, len(t))
		for _, k := range keys {
			cp[k] = walk(t[k], path+"."+k, detectors, excepted, out)
		}
		return cp
	default:
		return v
	}
}

// Summary is the findings in one line for a timeline marker or an error.
func Summary(fs []Finding) string {
	parts := make([]string, 0, len(fs))
	for i, f := range fs {
		if i == 3 {
			parts = append(parts, fmt.Sprintf("and %d more", len(fs)-3))
			break
		}
		parts = append(parts, f.Reason())
	}
	return strings.Join(parts, "; ")
}
