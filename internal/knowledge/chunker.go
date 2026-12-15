package knowledge

import (
	"crypto/sha256"
	"encoding/hex"
	"strings"
)

const (
	defaultChunkLines = 40
	defaultChunkBytes = 2048
)

// ChunkSlice is one deterministic slice of a text artifact with exact 1-based
// line numbers and 0-based byte offsets into the original text.
type ChunkSlice struct {
	Index       int
	StartLine   int
	EndLine     int
	ByteStart   int
	ByteEnd     int
	Content     string
	ContentHash string
}

// ChunkText splits text into bounded chunks on line boundaries, preferring
// markdown heading or blank-line boundaries once a chunk is at least half full.
// Offsets are exact byte offsets into text and 1-based inclusive line numbers.
func ChunkText(text string, maxLines, maxBytes int) []ChunkSlice {
	if strings.TrimSpace(text) == "" {
		return nil
	}
	if maxLines <= 0 {
		maxLines = defaultChunkLines
	}
	if maxBytes <= 0 {
		maxBytes = defaultChunkBytes
	}

	type lineSpan struct {
		start int
		end   int
		text  string
	}
	var lines []lineSpan
	offset := 0
	for offset < len(text) {
		nl := strings.IndexByte(text[offset:], '\n')
		var end int
		if nl < 0 {
			end = len(text)
		} else {
			end = offset + nl + 1
		}
		lines = append(lines, lineSpan{start: offset, end: end, text: text[offset:end]})
		offset = end
	}

	var out []ChunkSlice
	startIdx := 0
	for startIdx < len(lines) {
		endIdx := startIdx
		curBytes := 0
		for endIdx < len(lines) {
			l := lines[endIdx]
			if endIdx > startIdx && (endIdx-startIdx >= maxLines || curBytes+len(l.text) > maxBytes) {
				break
			}
			// Prefer breaking before a markdown heading when the chunk already has
			// meaningful content (>= half of maxLines or maxBytes).
			if endIdx > startIdx &&
				(endIdx-startIdx >= maxLines/2 || curBytes >= maxBytes/2) &&
				strings.HasPrefix(strings.TrimLeft(l.text, " \t"), "#") {
				break
			}
			curBytes += len(l.text)
			endIdx++
		}
		if endIdx == startIdx {
			endIdx = startIdx + 1
		}

		bStart := lines[startIdx].start
		bEnd := lines[endIdx-1].end
		raw := text[bStart:bEnd]
		trimmed := strings.TrimSpace(raw)
		if trimmed != "" {
			sum := sha256.Sum256([]byte(trimmed))
			out = append(out, ChunkSlice{
				Index:       len(out),
				StartLine:   startIdx + 1,
				EndLine:     endIdx,
				ByteStart:   bStart,
				ByteEnd:     bEnd,
				Content:     trimmed,
				ContentHash: hex.EncodeToString(sum[:8]),
			})
		}
		startIdx = endIdx
	}
	return out
}

// extractTitle returns the first markdown heading line in text, or fallback.
func extractTitle(text, fallback string) string {
	for _, line := range strings.Split(text, "\n") {
		t := strings.TrimSpace(line)
		if strings.HasPrefix(t, "#") {
			t = strings.TrimSpace(strings.TrimLeft(t, "#"))
			if t != "" {
				if len(t) > 120 {
					t = t[:120]
				}
				return t
			}
		}
	}
	return fallback
}
