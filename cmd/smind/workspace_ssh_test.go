package main

import (
	"os"
	"strings"
	"testing"
)

func TestCmdWorkspaceSSH_ArgValidation(t *testing.T) {
	t.Parallel()
	for _, args := range [][]string{
		{},
		{"notanint"},
		{"0"},
		{"1", "bogus"},
		{"1", "set"},
		{"1", "set", "user@host:/repo", "--unknown", "x"},
		{"1", "clear", "extra"},
	} {
		if code := cmdWorkspaceSSH(args); code != 2 {
			t.Errorf("cmdWorkspaceSSH(%v) = %d, want 2", args, code)
		}
	}
}

func TestPrintWorkspaceSSH(t *testing.T) {
	t.Parallel()
	f, err := os.CreateTemp(t.TempDir(), "out")
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()

	printWorkspaceSSH(f, workspaceSSHReply{WorkspaceID: 3, Enabled: false})
	printWorkspaceSSH(f, workspaceSSHReply{
		WorkspaceID: 4,
		Enabled:     true,
		Display:     "alice@gpu.example.com:/srv/repo",
		Target: &struct {
			User     string `json:"user"`
			Host     string `json:"host"`
			Port     int    `json:"port"`
			RepoPath string `json:"repoPath"`
			Claude   string `json:"claude"`
		}{User: "alice", Host: "gpu.example.com", Port: 2222, RepoPath: "/srv/repo", Claude: "/opt/claude"},
	})
	b, err := os.ReadFile(f.Name())
	if err != nil {
		t.Fatal(err)
	}
	out := string(b)
	for _, want := range []string{
		"sshTarget: local (none)",
		"sshTarget: alice@gpu.example.com:/srv/repo",
		"port: 2222",
		"claude: /opt/claude",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("output missing %q:\n%s", want, out)
		}
	}
}
