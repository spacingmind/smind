package gitsafe

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func TestCloneCommand_IsolatesConfig(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	for _, key := range []string{"GIT_CONFIG_COUNT", "GIT_CONFIG_KEY_0", "GIT_CONFIG_VALUE_0", "GIT_CONFIG_PARAMETERS", "GIT_CONFIG_GLOBAL", "GIT_CONFIG_SYSTEM", "GIT_DIR", "GIT_WORK_TREE", "GIT_INDEX_FILE", "GIT_COMMON_DIR", "GIT_OBJECT_DIRECTORY", "GIT_ALTERNATE_OBJECT_DIRECTORIES", "GIT_TEMPLATE_DIR", "GIT_SSH", "GIT_SSH_COMMAND", "GIT_SSH_VARIANT", "GIT_EXEC_PATH", "GIT_ALLOW_PROTOCOL", "GIT_PROTOCOL_FROM_USER", "GIT_TRACE"} {
		t.Setenv(key, "hostile-inherited")
	}
	global := `[url "ext::sh hostile-rewrite"]
 insteadOf = https://
[credential]
 helper = trusted-host-helper
[credential "https://github.com"]
 helper = !gh auth git-credential
[core]
 sshCommand = hostile-ssh
 hooksPath = hostile-hooks
`
	if err := os.WriteFile(filepath.Join(home, ".gitconfig"), []byte(global), 0600); err != nil {
		t.Fatal(err)
	}
	parent := t.TempDir()
	if err := os.Mkdir(filepath.Join(parent, ".git"), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(parent, ".git", "config"), []byte("[credential]\n helper = hostile-repo-helper\n"), 0600); err != nil {
		t.Fatal(err)
	}
	stage := filepath.Join(parent, "stage")
	if err := os.Mkdir(stage, 0700); err != nil {
		t.Fatal(err)
	}
	args, env, err := CloneCommand(context.Background(), stage, "config", "--list")
	if err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command("git", args...)
	cmd.Dir = stage
	cmd.Env = env
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("isolated config: %v %s", err, out)
	}
	text := string(out)
	if strings.Contains(text, "hostile") {
		t.Fatalf("hostile config survived: %s", text)
	}
	for _, want := range []string{"credential.helper=trusted-host-helper", "credential.https://github.com.helper=!gh auth git-credential", "protocol.allow=never", "protocol.https.allow=always", "protocol.ssh.allow=always", "core.sshcommand=ssh -o BatchMode=yes"} {
		if !strings.Contains(text, want) {
			t.Errorf("missing %q in %s", want, text)
		}
	}
}
