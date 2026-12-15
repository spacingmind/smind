package sshtarget_test

import (
	"context"
	"slices"
	"strings"
	"testing"

	"github.com/spacingmind/smind/internal/sshtarget"
	"github.com/spacingmind/smind/internal/sshtarget/sshfake"
)

func TestParse(t *testing.T) {
	t.Parallel()
	for in, want := range map[string]sshtarget.Target{
		"alice@build.example.com:/srv/repo": {User: "alice", Host: "build.example.com", RepoPath: "/srv/repo"},
		"gpu1:/home/a/proj":                 {Host: "gpu1", RepoPath: "/home/a/proj"},
		"ssh://bob@10.0.0.5:2222/opt/repo":  {User: "bob", Host: "10.0.0.5", Port: 2222, RepoPath: "/opt/repo"},
	} {
		got, err := sshtarget.Parse(in)
		if err != nil || got != want {
			t.Errorf("Parse(%q) = %+v, %v; want %+v", in, got, err, want)
		}
	}
	for _, bad := range []string{
		"", "host", "host:relative/path", "-oProxyCommand=x:/repo", "a@-evil:/repo", "host:/a\nb",
		"ssh://u:secret@host/repo", "a b@host:/repo",
	} {
		if got, err := sshtarget.Parse(bad); err == nil {
			t.Errorf("Parse(%q) = %+v, want an error", bad, got)
		}
	}
}

// Credentials: ssh never prompts, host keys are verified, nothing is forwarded,
// and a Target has no field a secret could be stored in.
func TestBaseArgs_NoCredentialsNoForwarding(t *testing.T) {
	t.Parallel()
	args := sshtarget.BaseArgs(sshtarget.Target{User: "alice", Host: "h", Port: 2200, RepoPath: "/r"})
	for _, want := range []string{"BatchMode=yes", "StrictHostKeyChecking=yes", "ForwardAgent=no", "ClearAllForwardings=yes"} {
		if !slices.Contains(args, want) {
			t.Errorf("args %v miss %s", args, want)
		}
	}
	if args[len(args)-2] != "--" || args[len(args)-1] != "h" {
		t.Errorf("destination must follow --: %v", args)
	}
	for _, a := range args {
		if strings.Contains(strings.ToLower(a), "identity") || a == "-i" {
			t.Errorf("args carry a key: %v", args)
		}
	}
}

func TestLauncher_RemoteCommandIsQuotedAndEnvIsAllowlisted(t *testing.T) {
	tgt := sshtarget.Target{Host: "h", RepoPath: "/srv/r"}
	_, env, err := sshtarget.Launcher(tgt, "/srv/wt dir", []string{
		"CLAUDE_CODE_USER_DIALOG_TIMEOUT_MS=3600000", "ANTHROPIC_API_KEY=sk-secret", "SMIND_TOKEN=tok",
	})
	if err != nil {
		t.Fatal(err)
	}
	raw := strings.TrimPrefix(env[0], sshtarget.ExecEnv+"=")
	if strings.Contains(raw, "sk-secret") || strings.Contains(raw, "tok") {
		t.Fatalf("launch spec leaks daemon env: %s", raw)
	}
	argv, err := sshtarget.LaunchArgv(raw, []string{"--print", "it's; $(rm -rf /)"})
	if err != nil {
		t.Fatal(err)
	}
	if argv[0] != "ssh" {
		t.Fatalf("argv = %v", argv)
	}
	want := `cd '/srv/wt dir' && exec env 'CLAUDE_CODE_USER_DIALOG_TIMEOUT_MS=3600000' 'claude' '--print' 'it'\''s; $(rm -rf /)'`
	if got := argv[len(argv)-1]; got != want {
		t.Fatalf("remote command\n got %s\nwant %s", got, want)
	}
	if _, err := sshtarget.LaunchArgv(`{"target":{"host":"-oProxyCommand=x","repoPath":"/r"},"dir":"/d"}`, nil); err == nil {
		t.Fatal("a hostile host reached ssh")
	}
}

func TestProvisionDiffRemove_RemoteCommands(t *testing.T) {
	t.Parallel()
	fake := &sshfake.Runner{Diff: "diff --git a/x b/x\n"}
	tgt := sshtarget.Target{Host: "h", RepoPath: "/srv/repo"}
	wt, err := sshtarget.Provision(context.Background(), fake, tgt, "fix-1", "smind/task-fix-1")
	if err != nil {
		t.Fatal(err)
	}
	if wt.Path != "/srv/.smind-worktrees/repo/fix-1" || wt.BaseSha != sshfake.BaseSha {
		t.Fatalf("worktree = %+v", wt)
	}
	got, err := sshtarget.Diff(context.Background(), fake, tgt, wt.Path, wt.BaseSha)
	if err != nil || got != fake.Diff {
		t.Fatalf("Diff = %q, %v", got, err)
	}
	if err := sshtarget.Remove(context.Background(), fake, tgt, wt.Path); err != nil {
		t.Fatal(err)
	}
	calls := fake.Calls()
	if len(calls) != 3 || !strings.Contains(calls[0].Cmd, "uname -s") || !strings.Contains(calls[0].Cmd, "worktree add") {
		t.Fatalf("calls = %+v", calls)
	}
	if !strings.Contains(calls[2].Cmd, "smind checkpoint") || strings.Contains(calls[2].Cmd, "branch -D") {
		t.Fatalf("remove must checkpoint and keep the branch: %s", calls[2].Cmd)
	}
	if _, err := sshtarget.Diff(context.Background(), fake, tgt, wt.Path, "HEAD;rm"); err == nil {
		t.Fatal("a non-hex base reached the remote shell")
	}
}
