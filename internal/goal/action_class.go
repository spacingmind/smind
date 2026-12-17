package goal

import (
	"fmt"
	"strings"
	"unicode"
)

// Action classes (#1583): what an MCP tool call does in the world, from
// reading to signing. A goal's agents run MCP tools the daemon cannot judge
// by their path, so each tool resolves to one class: an exact row in the
// Human's class table, then a row for its whole server, then the built-in
// default below. A tool the default cannot place is ClassLegal, the highest
// class, so an unknown tool is never treated as a harmless one.

// ActionClass is the class of an MCP tool call.
type ActionClass string

const (
	// ClassRead only observes: get, list, search.
	ClassRead ActionClass = "read"
	// ClassDraft prepares something a person still sends.
	ClassDraft ActionClass = "draft"
	// ClassSendPrivate sends a private message to a person.
	ClassSendPrivate ActionClass = "send_private"
	// ClassPublish writes where others see it: a comment, an issue, a merge,
	// a post to a shared channel.
	ClassPublish ActionClass = "publish"
	// ClassMoney moves or commits money.
	ClassMoney ActionClass = "money"
	// ClassLegal signs or accepts something on the Human's behalf; every tool
	// the default cannot place lands here too.
	ClassLegal ActionClass = "legal"
)

// ActionClasses lists the classes from lowest to highest.
var ActionClasses = []ActionClass{ClassRead, ClassDraft, ClassSendPrivate, ClassPublish, ClassMoney, ClassLegal}

// Valid reports whether c is one of ActionClasses.
func (c ActionClass) Valid() bool { return c.rank() >= 0 }

func (c ActionClass) rank() int {
	for i, x := range ActionClasses {
		if x == c {
			return i
		}
	}
	return -1
}

// Above reports whether c is a higher class than o.
func (c ActionClass) Above(o ActionClass) bool { return c.rank() > o.rank() }

// RefusedForAgents reports whether an agent may never make a call of class
// c, whatever the goal's settings: money and legal acts stay the Human's.
func (c ActionClass) RefusedForAgents() bool { return c == ClassMoney || c == ClassLegal }

// ParseActionClass returns the class named s.
func ParseActionClass(s string) (ActionClass, error) {
	c := ActionClass(strings.TrimSpace(s))
	if !c.Valid() {
		return "", fmt.Errorf("action class %q: want one of read, draft, send_private, publish, money, legal", s)
	}
	return c, nil
}

// MaxActionToolBytes caps a class table key.
const MaxActionToolBytes = 256

// ActionServerKey is the class table key that covers every tool of server.
func ActionServerKey(server string) string { return "mcp__" + server + "__*" }

// SplitMCPTool splits a tool name the CLI gives as mcp__<server>__<tool>.
// Any other name (an ACP adapter's bare or dotted name) has no server.
func SplitMCPTool(name string) (server, tool string) {
	if rest, ok := strings.CutPrefix(name, "mcp__"); ok {
		if s, t, ok := strings.Cut(rest, "__"); ok && s != "" && t != "" {
			return s, t
		}
	}
	return "", name
}

// The verb words of the built-in default. A tool name is cut into words
// (create_issue, createIssue, github.create-issue); the first word is its
// verb, and the other words name what it acts on.
var (
	readVerbs = words("get list search read fetch find query view show describe lookup count check browse peek inspect download export resolve whoami status")
	// moneyVerbs and moneyNouns: a tool that pays, or creates or sends a
	// payment, charge, refund, transfer or payout.
	moneyVerbs   = words("pay charge refund transfer purchase buy checkout withdraw deposit payout tip donate")
	moneyNouns   = words("payment payments charge charges refund refunds transfer transfers payout payouts invoice invoices subscription subscriptions order orders checkout")
	legalVerbs   = words("sign accept agree consent countersign notarize")
	publishVerbs = words("publish post comment merge tweet share release announce broadcast")
	publishNouns = words("comment comments issue issues pr pull merge channel channels release releases post posts review discussion discussions tweet thread")
	sendVerbs    = words("send reply forward message email mail dm")
)

func words(s string) map[string]bool {
	m := map[string]bool{}
	for _, w := range strings.Fields(s) {
		m[w] = true
	}
	return m
}

// toolWords cuts the tool part of name into lower-case words at _, -, ., :
// and lower-to-upper case changes.
func toolWords(name string) []string {
	_, tool := SplitMCPTool(name)
	var out []string
	var cur []rune
	flush := func() {
		if len(cur) > 0 {
			out = append(out, strings.ToLower(string(cur)))
			cur = cur[:0]
		}
	}
	prevLower := false
	for _, r := range tool {
		switch {
		case r == '_' || r == '-' || r == '.' || r == ':' || r == '/' || unicode.IsSpace(r):
			flush()
			prevLower = false
		case unicode.IsUpper(r) && prevLower:
			flush()
			cur = append(cur, r)
			prevLower = false
		default:
			cur = append(cur, r)
			prevLower = unicode.IsLower(r) || unicode.IsDigit(r)
		}
	}
	flush()
	// An ACP name may carry its server first (github.create_issue): the verb
	// is the first word that is one, so skip leading words the lists do not
	// know only when a later word is a known verb.
	for i, w := range out {
		if isVerb(w) {
			return out[i:]
		}
	}
	return out
}

func isVerb(w string) bool {
	return readVerbs[w] || moneyVerbs[w] || legalVerbs[w] || publishVerbs[w] || sendVerbs[w] || w == "draft" ||
		w == "create" || w == "update" || w == "delete" || w == "add" || w == "remove" || w == "set" || w == "edit"
}

// DefaultActionClass is the built-in class of an MCP tool, by its verb: a
// read verb is ClassRead, a draft is ClassDraft, a private send is
// ClassSendPrivate, a comment, issue, merge or channel post is ClassPublish,
// a payment is ClassMoney, a signature or acceptance is ClassLegal, and
// anything else is ClassLegal.
func DefaultActionClass(name string) ActionClass {
	ws := toolWords(name)
	if len(ws) == 0 {
		return ClassLegal
	}
	verb, rest := ws[0], ws[1:]
	has := func(set map[string]bool) bool {
		for _, w := range rest {
			if set[w] {
				return true
			}
		}
		return false
	}
	switch {
	case readVerbs[verb]:
		return ClassRead
	case moneyVerbs[verb] || has(moneyNouns):
		return ClassMoney
	case legalVerbs[verb]:
		return ClassLegal
	case verb == "draft" || has(map[string]bool{"draft": true, "drafts": true}):
		return ClassDraft
	case publishVerbs[verb] || has(publishNouns):
		return ClassPublish
	case sendVerbs[verb]:
		return ClassSendPrivate
	}
	return ClassLegal
}
