package wsapi

import (
	"strings"
	"testing"
)

func TestWsapi_DiffTruncatedFlag(t *testing.T) {
	big := strings.Repeat("é", ResponseCapBytes) // 2 bytes each: twice the cap
	got, cut := capText(big, ResponseCapBytes)
	if !cut || len(got) > ResponseCapBytes {
		t.Fatalf("capText cut=%v len=%d, want cut within %d", cut, len(got), ResponseCapBytes)
	}
	if strings.ContainsRune(got, '�') {
		t.Fatal("capText split a UTF-8 rune")
	}
	small, cut := capText("diff", ResponseCapBytes)
	if cut || small != "diff" {
		t.Fatalf("small diff cut=%v %q", cut, small)
	}
	evs := make([]runLogEvent, 10)
	for i := range evs {
		evs[i] = runLogEvent{Type: "chunk", Text: strings.Repeat("x", ResponseCapBytes/4)}
	}
	kept, cut := capLogEvents(evs, ResponseCapBytes)
	if !cut || len(kept) >= len(evs) || len(kept) == 0 {
		t.Fatalf("capLogEvents kept %d of %d cut=%v", len(kept), len(evs), cut)
	}
}
