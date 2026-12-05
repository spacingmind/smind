package main

import (
	"bytes"
	"context"
	"strings"
	"testing"

	"github.com/spacingmind/smind/internal/permpolicy"
)

func TestCLI_PermissionChatSendCreate(t *testing.T) {
	calls := stubPermissionDaemon(t, map[string]any{"id": 9, "supervisorTaskId": 1, "supervisorProfileId": 2, "targetTaskId": 3, "targetChatId": 4}, nil)
	var out, errb bytes.Buffer
	if code := runPermission(context.Background(), []string{"chat-send", "create", "1", "2", "3", "4"}, &out, &errb); code != 0 {
		t.Fatalf("code %d: %s", code, errb.String())
	}
	c := (*calls)[0]
	if c["method"] != "chat.sendGrant.create" || c["supervisorTaskId"] != int64(1) || c["supervisorProfileId"] != int64(2) || c["targetTaskId"] != int64(3) || c["targetChatId"] != int64(4) {
		t.Errorf("call = %v", c)
	}
	if !strings.Contains(out.String(), "grant 9") {
		t.Errorf("stdout %q", out.String())
	}
}

func TestCLI_PermissionChatSendListAndRevoke(t *testing.T) {
	calls := stubPermissionDaemon(t, []map[string]any{{"id": 9, "supervisorTaskId": 1, "supervisorProfileId": 2, "targetTaskId": 3, "targetChatId": 4}}, nil)
	var out, errb bytes.Buffer
	if code := runPermission(context.Background(), []string{"chat-send", "list", "4"}, &out, &errb); code != 0 {
		t.Fatalf("code %d: %s", code, errb.String())
	}
	if c := (*calls)[0]; c["method"] != "chat.sendGrant.list" || c["targetChatId"] != int64(4) {
		t.Errorf("call = %v", c)
	}
	if !strings.Contains(out.String(), "active") {
		t.Errorf("stdout %q", out.String())
	}
	stubPermissionDaemon(t, map[string]any{"id": 9, "revokedAt": "2026-12-05T00:00:00Z"}, nil)
	out.Reset()
	if code := runPermission(context.Background(), []string{"chat-send", "revoke", "9"}, &out, &errb); code != 0 {
		t.Fatalf("code %d: %s", code, errb.String())
	}
	if !strings.Contains(out.String(), "grant 9 revoked") {
		t.Errorf("stdout %q", out.String())
	}
}

func TestCLI_PermissionChatSendUsageErrors(t *testing.T) {
	var out, errb bytes.Buffer
	for _, args := range [][]string{{"chat-send"}, {"chat-send", "bogus"}, {"chat-send", "create", "1", "2", "3"}, {"chat-send", "create", "1", "2", "3", "x"}, {"chat-send", "list"}, {"chat-send", "list", "0"}, {"chat-send", "revoke", "1", "2"}} {
		if code := runPermission(context.Background(), args, &out, &errb); code != 2 {
			t.Errorf("%v: code %d, want 2", args, code)
		}
	}
}

func TestPermissionChatSendIsHumanOnly(t *testing.T) {
	if !permpolicy.HumanOnlyCLI([]string{"permission", "chat-send", "create", "1", "2", "3", "4"}) {
		t.Error("permission chat-send must be human-only CLI")
	}
}
