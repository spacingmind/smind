package workspace

import (
	"strings"
	"unicode/utf8"

	"github.com/spacingmind/smind/internal/store"
)

const (
	companyHeader = "[Company profile from the Human]\n"
	companyFooter = "[End of company profile]\n"
	companyCut    = "[Profile cut to fit the size cap]\n"
)

// CompanyProfileSeed is the company profile block put ahead of a new chat's
// first prompt (#1573): each non-empty field under its label, fenced, never
// longer than capBytes (store.CompanyProfilePromptCap in production). A
// profile longer than that is cut on a line or rune boundary and says so.
// "" for an empty profile.
func CompanyProfileSeed(p store.CompanyProfile, capBytes int) string {
	p = p.Normalize()
	if p.Empty() {
		return ""
	}
	var body strings.Builder
	for _, f := range p.Fields() {
		if f.Value == "" {
			continue
		}
		body.WriteString(f.Label + ":\n" + f.Value + "\n")
	}
	text := body.String()
	fixed := len(companyHeader) + len(companyFooter)
	if fixed+len(text) <= capBytes {
		return companyHeader + text + companyFooter
	}
	room := capBytes - fixed - len(companyCut)
	if room <= 0 {
		return ""
	}
	return companyHeader + cutText(text, room) + companyCut + companyFooter
}

// cutText returns at most n bytes of s, ending at the last full line when
// one fits in the second half, otherwise on a rune boundary, with a final
// newline.
func cutText(s string, n int) string {
	if n <= 1 {
		return ""
	}
	s = s[:n-1]
	for len(s) > 0 && !utf8.ValidString(s) {
		s = s[:len(s)-1]
	}
	if i := strings.LastIndexByte(s, '\n'); i >= len(s)/2 {
		return s[:i+1]
	}
	return s + "\n"
}
