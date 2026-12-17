package fasttools

import (
	"errors"
	"fmt"
	"strconv"
	"strings"
)

// SliceRequest asks for lines Start to End (1-based, inclusive) of Path. End 0
// means Start plus 199 lines.
type SliceRequest struct {
	Path  string `json:"path"`
	Start int    `json:"start,omitempty"`
	End   int    `json:"end,omitempty"`
}

// Slice is one answered range: Text has each line prefixed with its number.
type Slice struct {
	Path       string `json:"path"`
	Start      int    `json:"start"`
	End        int    `json:"end"`
	TotalLines int    `json:"totalLines"`
	Text       string `json:"text,omitempty"`
	Truncated  bool   `json:"truncated,omitempty"`
	Error      string `json:"error,omitempty"`
}

// defaultSliceLines is the span of a slice with no End.
const defaultSliceLines = 200

// Slices answers up to MaxQueries ranges, in order.
func (t *Tools) Slices(reqs []SliceRequest) ([]Slice, error) {
	if len(reqs) == 0 {
		return nil, errors.New("fast_slice: at least one range is required")
	}
	if len(reqs) > MaxQueries {
		return nil, fmt.Errorf("fast_slice: at most %d ranges per call, got %d", MaxQueries, len(reqs))
	}
	b := &budget{left: MaxTotalBytes}
	out := make([]Slice, 0, len(reqs))
	for _, r := range reqs {
		s := Slice{Path: r.Path, Start: r.Start, End: r.End}
		if err := t.slice(r, &s, b); err != nil {
			s.Error = err.Error()
		}
		out = append(out, s)
	}
	return out, nil
}

func (t *Tools) slice(r SliceRequest, s *Slice, b *budget) error {
	abs, data, err := t.readFile(r.Path)
	if err != nil {
		return err
	}
	s.Path = t.rel(abs)
	text := strings.TrimSuffix(string(data), "\n")
	var lines []string
	if text != "" {
		lines = strings.Split(text, "\n")
	}
	s.TotalLines = len(lines)
	start := r.Start
	if start <= 0 {
		start = 1
	}
	end := r.End
	if end <= 0 {
		end = start + defaultSliceLines - 1
	}
	if end < start {
		return fmt.Errorf("end %d is before start %d", end, start)
	}
	if end-start+1 > MaxSliceLines {
		end = start + MaxSliceLines - 1
		s.Truncated = true
	}
	if end > len(lines) {
		end = len(lines)
	}
	s.Start, s.End = start, end
	if start > len(lines) {
		return nil
	}
	var sb strings.Builder
	width := len(strconv.Itoa(end))
	for i := start; i <= end; i++ {
		line := fmt.Sprintf("%*d  %s\n", width, i, cut(lines[i-1], 2000))
		if sb.Len()+len(line) > MaxBytesPerQuery || !b.take(len(line)) {
			s.End = i - 1
			s.Truncated = true
			break
		}
		sb.WriteString(line)
	}
	s.Text = sb.String()
	return nil
}
