package taskrunner

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func numberedLines(n int) string {
	var sb strings.Builder
	for i := 1; i <= n; i++ {
		sb.WriteString("line ")
		sb.WriteString(strings.Repeat("x", i%7))
		sb.WriteString(string(rune('a' + i%26)))
		sb.WriteString("\n")
	}
	return sb.String()
}

func writeCall(t *testing.T, kind, path, content string) json.RawMessage {
	t.Helper()
	b, err := json.Marshal(map[string]any{
		"toolCallId": "1", "title": "Write file: " + path, "kind": kind, "status": "pending",
		"locations": []map[string]string{{"path": path}},
		"rawInput":  map[string]string{"path": path, "content": content},
	})
	if err != nil {
		t.Fatal(err)
	}
	return b
}

func mustWrite(t *testing.T, p, s string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte(s), 0o644); err != nil {
		t.Fatal(err)
	}
}

// assertHiddenOverwrite checks the danger signal survives redaction: the
// overwrite is flagged, but no existing contents leak.
func assertHiddenOverwrite(t *testing.T, d *PermissionDetail) {
	t.Helper()
	if !d.ReplacesExisting || d.Diff != "" || d.ExistingBytes != nil || d.ExistingLines != nil || !d.Redacted {
		t.Fatalf("want hidden-but-flagged overwrite, got %+v", d)
	}
}

func TestPermissionDetail_WriteReplacesExistingFile(t *testing.T) {
	wt := t.TempDir()
	mustWrite(t, filepath.Join(wt, "a/b.txt"), "one\ntwo\nthree\n")
	d := BuildPermissionDetail(wt, writeCall(t, "edit", "a/b.txt", "one\nTWO\n"))
	if d == nil || d.Kind != "write" || !d.ReplacesExisting {
		t.Fatalf("detail = %+v", d)
	}
	if *d.ExistingLines != 3 || *d.ExistingBytes != 14 || d.NewLines != 2 {
		t.Fatalf("stats = %+v", d)
	}
	if !strings.Contains(d.Diff, "-two") || !strings.Contains(d.Diff, "+TWO") || !strings.Contains(d.Diff, "-three") {
		t.Fatalf("diff = %q", d.Diff)
	}
	if d.Preview != "one\nTWO\n" {
		t.Fatalf("preview = %q", d.Preview)
	}
}

func TestPermissionDetail_WriteNewFile(t *testing.T) {
	wt := t.TempDir()
	d := BuildPermissionDetail(wt, writeCall(t, "edit", "new.txt", "a\nb\n"))
	if d == nil || d.ReplacesExisting || d.ExistingBytes != nil || d.Diff != "" || d.Redacted {
		t.Fatalf("detail = %+v", d)
	}
	if d.NewLines != 2 {
		t.Fatalf("newLines = %d, want 2", d.NewLines)
	}
}

func TestPermissionDetail_LargeShrinkFlag(t *testing.T) {
	wt := t.TempDir()
	mustWrite(t, filepath.Join(wt, "f.txt"), numberedLines(30))
	if d := BuildPermissionDetail(wt, writeCall(t, "edit", "f.txt", numberedLines(14))); !d.LargeShrink {
		t.Fatalf("expected largeShrink: %+v", d)
	}
	if d := BuildPermissionDetail(wt, writeCall(t, "edit", "f.txt", numberedLines(15))); d.LargeShrink {
		t.Fatalf("15 of 30 is not under half: %+v", d)
	}
	mustWrite(t, filepath.Join(wt, "small.txt"), numberedLines(19))
	if d := BuildPermissionDetail(wt, writeCall(t, "edit", "small.txt", "x\n")); d.LargeShrink {
		t.Fatalf("existing < 20 lines must not flag: %+v", d)
	}
}

func TestPermissionDetail_CapsPreviewAndDiff(t *testing.T) {
	wt := t.TempDir()
	mustWrite(t, filepath.Join(wt, "big.txt"), numberedLines(500))
	newContent := strings.Repeat("é", 10000) + "\n" + numberedLines(400)
	d := BuildPermissionDetail(wt, writeCall(t, "edit", "big.txt", newContent))
	if !d.Truncated {
		t.Fatal("expected truncated")
	}
	if len(d.Preview) > 4096 || strings.Count(d.Preview, "\n") > 60 {
		t.Fatalf("preview too big: %d", len(d.Preview))
	}
	if len(d.Diff) > 8192 || strings.Count(d.Diff, "\n") > 200 {
		t.Fatalf("diff too big: %d", len(d.Diff))
	}
	if !strings.HasPrefix(d.Preview, "é") || strings.ContainsRune(d.Preview, '�') {
		t.Fatal("preview cut mid-rune")
	}
	cmd, _ := json.Marshal(map[string]any{"kind": "execute", "rawInput": map[string]string{"command": strings.Repeat("a", 5000)}})
	c := BuildPermissionDetail(wt, cmd)
	if c == nil || len(c.Command) != 2048 || !c.Truncated {
		t.Fatalf("command = %+v", c)
	}
}

func TestPermissionDetail_SensitivePathRedactsExisting(t *testing.T) {
	wt := t.TempDir()
	mustWrite(t, filepath.Join(wt, ".env"), "SECRET=hunter2\n")
	d := BuildPermissionDetail(wt, writeCall(t, "edit", ".env", "A=1\n"))
	if !d.Redacted || d.Diff != "" || d.Preview != "" || d.ExistingBytes != nil || d.ExistingLines != nil || d.NewLines != 1 {
		t.Fatalf("detail = %+v", d)
	}
	assertHiddenOverwrite(t, d)
	for _, name := range []string{"server.pem", "id_rsa", "My_Credentials.json", "app.key", "client-SECRET.txt"} {
		mustWrite(t, filepath.Join(wt, name), "hunter2\n")
		d := BuildPermissionDetail(wt, writeCall(t, "edit", name, "x\n"))
		if !d.Redacted || d.Diff != "" || d.ExistingBytes != nil {
			t.Fatalf("%s: %+v", name, d)
		}
		assertHiddenOverwrite(t, d)
	}
}

func TestPermissionDetail_PathOutsideWorktreeRedactsExisting(t *testing.T) {
	wt, other := t.TempDir(), t.TempDir()
	outside := filepath.Join(other, "o.txt")
	mustWrite(t, outside, "hunter2\n")
	for _, p := range []string{outside, "../" + filepath.Base(other) + "/o.txt"} {
		d := BuildPermissionDetail(wt, writeCall(t, "edit", p, "x\n"))
		if !d.Redacted || d.Diff != "" || d.ExistingBytes != nil || !d.OutsideWorktree {
			t.Fatalf("%s: %+v", p, d)
		}
		assertHiddenOverwrite(t, d)
	}
}

func TestPermissionDetail_SymlinkEscapeRedacts(t *testing.T) {
	wt, other := t.TempDir(), t.TempDir()
	outside := filepath.Join(other, "o.txt")
	mustWrite(t, outside, "hunter2\n")
	if err := os.Symlink(outside, filepath.Join(wt, "link.txt")); err != nil {
		t.Skip(err)
	}
	d := BuildPermissionDetail(wt, writeCall(t, "edit", "link.txt", "x\n"))
	if !d.Redacted || d.Diff != "" || d.ExistingBytes != nil || !d.OutsideWorktree {
		t.Fatalf("detail = %+v", d)
	}
	assertHiddenOverwrite(t, d)
}

func TestPermissionDetail_NonWriteToolHasNoDetail(t *testing.T) {
	for _, kind := range []string{"read", "search", "fetch", "think", "other", ""} {
		if d := BuildPermissionDetail(t.TempDir(), writeCall(t, kind, "a.txt", "x")); d != nil {
			t.Fatalf("kind %q: %+v", kind, d)
		}
	}
	if BuildPermissionDetail(t.TempDir(), json.RawMessage(`not json`)) != nil {
		t.Fatal("unparsable must be nil")
	}
}

func TestPermissionDetail_EditToolShowsOldNewDiff(t *testing.T) {
	raw, _ := json.Marshal(map[string]any{
		"title": "Edit file: a.go", "kind": "edit",
		"rawInput": map[string]string{"path": "a.go", "old_text": "foo\nbar\n", "new_text": "foo\nbaz\n"},
	})
	d := BuildPermissionDetail(t.TempDir(), raw)
	if d == nil || d.Kind != "edit" || !d.ReplacesExisting {
		t.Fatalf("detail = %+v", d)
	}
	if d.ExistingLines == nil || *d.ExistingLines != 2 || d.ExistingBytes == nil || *d.ExistingBytes != len("foo\nbar\n") {
		t.Fatalf("existing = %+v/%+v", d.ExistingLines, d.ExistingBytes)
	}
	if !strings.Contains(d.Diff, "-bar") || !strings.Contains(d.Diff, "+baz") {
		t.Fatalf("diff = %q", d.Diff)
	}
}

func TestPermissionDetail_EditContentDiffCarriesExistingFacts(t *testing.T) {
	// ACP permission tool calls (as sent by the UAT agent) carry the diff in
	// content[], not rawInput old_text/new_text. The detail must carry the same
	// existing-file facts as the summary so the UI never says "new file".
	oldText := "x := 1\n"
	raw, _ := json.Marshal(map[string]any{
		"title": "Edit src/app.go", "kind": "edit",
		"locations": []map[string]any{{"path": "src/app.go"}},
		"content":   []map[string]any{{"type": "diff", "path": "src/app.go", "oldText": oldText, "newText": "x := 2\n"}},
	})
	d := BuildPermissionDetail(t.TempDir(), raw)
	if d == nil || d.Kind != "edit" || !d.ReplacesExisting {
		t.Fatalf("detail = %+v", d)
	}
	if d.ExistingLines == nil || *d.ExistingLines != 1 || d.ExistingBytes == nil || *d.ExistingBytes != len(oldText) {
		t.Fatalf("existing = %+v/%+v", d.ExistingLines, d.ExistingBytes)
	}
	if d.NewLines != 1 || d.NewBytes != len("x := 2\n") {
		t.Fatalf("new = %d/%d", d.NewLines, d.NewBytes)
	}
	if !strings.Contains(d.Diff, "-x := 1") || !strings.Contains(d.Diff, "+x := 2") {
		t.Fatalf("diff = %q", d.Diff)
	}
}

func TestPermissionDetail_NewFileOutsideWorktreeIsFlagged(t *testing.T) {
	wt, other := t.TempDir(), t.TempDir()
	for _, p := range []string{filepath.Join(other, "new.txt"), "../" + filepath.Base(other) + "/new.txt"} {
		d := BuildPermissionDetail(wt, writeCall(t, "edit", p, "x\n"))
		if d == nil || !d.OutsideWorktree || d.ReplacesExisting {
			t.Fatalf("%s: %+v", p, d)
		}
	}
	if d := BuildPermissionDetail(wt, writeCall(t, "edit", "sub/new.txt", "x\n")); d.OutsideWorktree {
		t.Fatalf("inside new file flagged outside: %+v", d)
	}
}
