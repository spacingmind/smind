package store

import "time"

// sqlTimeFormat is the UTC text form sqlUTC produces and sqlTimeParam
// renders: second precision, lexicographically chronological.
const sqlTimeFormat = "2006-01-02 15:04:05"

// sqlUTC renders the timestamp text in expr as UTC "YYYY-MM-DD HH:MM:SS", so
// two values compare (and order) correctly as text whatever their stored
// offset. modernc.org/sqlite stores a time.Time as Go's String()
// ("2006-01-02 15:04:05.999999999 -0700 MST", optionally with a monotonic
// " m=+..." suffix), whose trailing " -0700 MST" SQLite's date functions
// cannot parse; ISO-8601 forms go through datetime() unchanged. The offset of
// the Go form is rebuilt as "±HH:MM". An unparseable value yields NULL.
func sqlUTC(expr string) string {
	q := "(11 + instr(substr(" + expr + ", 12), ' '))"
	return "CASE WHEN instr(substr(" + expr + ", 12), ' ') = 0 THEN datetime(" + expr + ") ELSE datetime(" +
		"substr(" + expr + ", 1, " + q + " - 1) || ' ' || substr(" + expr + ", " + q + " + 1, 3) || ':' || substr(" + expr + ", " + q + " + 4, 2)) END"
}

// sqlTimeParam renders t for comparison with sqlUTC values.
func sqlTimeParam(t time.Time) string { return t.UTC().Format(sqlTimeFormat) }
