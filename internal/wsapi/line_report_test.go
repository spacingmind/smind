package wsapi

import (
	"context"
	"encoding/json"
	"path/filepath"
	"testing"

	"github.com/spacingmind/smind/internal/linereport"
	"github.com/spacingmind/smind/internal/store"
)

func TestLineReportRPC(t *testing.T) {
	t.Parallel()
	db, err := store.Open(filepath.Join(t.TempDir(), "smind.db"))
	if err != nil {
		t.Fatalf("store.Open: %v", err)
	}
	t.Cleanup(func() { _ = db.Close() })

	handler := handleLineReport(db)

	res, err := handler(context.Background(), &requestContext{}, json.RawMessage(`{"since":"7d"}`))
	if err != nil {
		t.Fatalf("line.report error: %v", err)
	}
	rep, ok := res.(linereport.Report)
	if !ok {
		t.Fatalf("unexpected result type %T", res)
	}
	if rep.SchemaVersion != linereport.SchemaVersion || len(rep.Stations) != 6 {
		t.Fatalf("rep = %+v", rep)
	}

	if _, err := handler(context.Background(), &requestContext{}, json.RawMessage(`{"since":"not-a-duration"}`)); err == nil {
		t.Fatalf("expected error for invalid since")
	}
	if _, err := handler(context.Background(), &requestContext{}, json.RawMessage(`{"workspaceId":-1}`)); err == nil {
		t.Fatalf("expected error for negative workspaceId")
	}
}
