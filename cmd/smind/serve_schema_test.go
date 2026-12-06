package main

import (
	"database/sql"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/spacingmind/smind/internal/testutil"
	_ "modernc.org/sqlite"
)

func TestServe_SchemaTooNew_ExitCodeAndMarker(t *testing.T) {
	testutil.Integration(t)
	home := t.TempDir()
	t.Setenv("SMIND_HOME", home)
	writePortConfig(t, home, freePort(t))

	dbPath := filepath.Join(home, "smind.db")
	raw, err := sql.Open("sqlite", dbPath)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := raw.Exec("PRAGMA user_version = 999"); err != nil {
		t.Fatal(err)
	}
	if err := raw.Close(); err != nil {
		t.Fatal(err)
	}

	bin := buildSmind(t)
	cmd := exec.Command(bin, "serve")
	cmd.Env = append(os.Environ(), "SMIND_HOME="+home)
	out, err := cmd.CombinedOutput()

	var exitErr *exec.ExitError
	if !errors.As(err, &exitErr) {
		t.Fatalf("smind serve err = %v, want exit error; output:\n%s", err, out)
	}
	if got := exitErr.ExitCode(); got != schemaTooNewExitCode {
		t.Fatalf("exit code = %d, want %d; output:\n%s", got, schemaTooNewExitCode, out)
	}
	output := string(out)
	if !strings.Contains(output, schemaTooNewMarkerPrefix) {
		t.Fatalf("output missing marker %q:\n%s", schemaTooNewMarkerPrefix, output)
	}
	if !strings.Contains(output, dbPath) {
		t.Fatalf("output missing db path %q:\n%s", dbPath, output)
	}
}
