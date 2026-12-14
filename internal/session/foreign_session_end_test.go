package session

import (
	"os"
	"path/filepath"
	"testing"
	"time"
)

// A headless `claude -p` worker spawned by a tool call inside the pane
// inherits AGENTDECK_INSTANCE_ID and fires SessionEnd (status "dead") when it
// exits. Its other events are rejected by the #1729 cwd guard; its SessionEnd
// used to slip past the terminal-event early return and flip the instance to
// error until the pane's next own hook.
func TestUpdateHookStatus_ForeignCwdSessionEndDoesNotFlipToDead(t *testing.T) {
	home := isolateHome1729(t)

	projDir := filepath.Join(home, "realproject")
	foreignTmp := filepath.Join(home, "fake-tmpdir", "T", "tmp9pxz1dzz")
	for _, d := range []string{projDir, foreignTmp} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			t.Fatalf("mkdir: %v", err)
		}
	}

	const own = "dddddddd-dddd-dddd-dddd-dddddddddddd"
	const worker = "eeeeeeee-eeee-eeee-eeee-eeeeeeeeeeee"
	inst := &Instance{
		ID:              "inst-foreign-session-end",
		Title:           "batch job",
		ProjectPath:     projDir,
		GroupPath:       DefaultGroupPath,
		Tool:            "claude",
		Status:          StatusRunning,
		ClaudeSessionID: own,
		CreatedAt:       time.Now(),
	}
	writeTranscript1349(t, inst, own, 10)

	inst.UpdateHookStatus(&HookStatus{
		Status:    "running",
		SessionID: own,
		Event:     "PreToolUse",
		UpdatedAt: time.Now().Add(-2 * time.Second),
		Cwd:       projDir,
	})

	// The worker's exit, written under this instance's id.
	inst.UpdateHookStatus(&HookStatus{
		Status:    "dead",
		SessionID: worker,
		Event:     "SessionEnd",
		UpdatedAt: time.Now().Add(-time.Second),
		Cwd:       foreignTmp,
	})

	if inst.hookStatus != "running" || inst.hookEvent != "PreToolUse" {
		t.Fatalf("foreign worker's SessionEnd stuck: want running/PreToolUse, got %q/%q", inst.hookStatus, inst.hookEvent)
	}
	if inst.ClaudeSessionID != own {
		t.Fatalf("binding changed: want %q, got %q", own, inst.ClaudeSessionID)
	}

	// Inside the project tree there is no evidence of another process, so a
	// SessionEnd under an unknown id still counts (as it always did): the
	// pane itself after /clear can exit before its first transcript line.
	// Missing conversation data alone never makes a record foreign.
	inst.UpdateHookStatus(&HookStatus{
		Status:    "dead",
		SessionID: worker,
		Event:     "SessionEnd",
		UpdatedAt: time.Now().Add(-500 * time.Millisecond),
		Cwd:       projDir,
	})
	if inst.hookStatus != "dead" {
		t.Fatalf("own-tree SessionEnd without a transcript rejected: want dead, got %q", inst.hookStatus)
	}
	if inst.ClaudeSessionID != own {
		t.Fatalf("binding changed on a terminal event: want %q, got %q", own, inst.ClaudeSessionID)
	}
	// Back to a live pane for the final case.
	inst.UpdateHookStatus(&HookStatus{
		Status:    "running",
		SessionID: own,
		Event:     "PreToolUse",
		UpdatedAt: time.Now().Add(-200 * time.Millisecond),
		Cwd:       projDir,
	})

	// The pane's own exit still lands.
	inst.UpdateHookStatus(&HookStatus{
		Status:    "dead",
		SessionID: own,
		Event:     "SessionEnd",
		UpdatedAt: time.Now(),
		Cwd:       projDir,
	})
	if inst.hookStatus != "dead" || inst.hookEvent != "SessionEnd" {
		t.Fatalf("own SessionEnd dropped: want dead/SessionEnd, got %q/%q", inst.hookStatus, inst.hookEvent)
	}
}

// A SessionEnd from a session id other than the bound one is the pane's own
// exit when it ran inside the instance's paths and left a transcript (the
// daemon missed a rebind): it must still count.
func TestUpdateHookStatus_OwnPathSessionEndWithTranscriptStillCounts(t *testing.T) {
	home := isolateHome1729(t)
	projDir := filepath.Join(home, "realproject")
	if err := os.MkdirAll(projDir, 0o755); err != nil {
		t.Fatalf("mkdir: %v", err)
	}
	const old = "dddddddd-dddd-dddd-dddd-dddddddddddd"
	const cur = "ffffffff-ffff-ffff-ffff-ffffffffffff"
	inst := &Instance{
		ID:              "inst-own-session-end",
		ProjectPath:     projDir,
		GroupPath:       DefaultGroupPath,
		Tool:            "claude",
		Status:          StatusRunning,
		ClaudeSessionID: old,
		CreatedAt:       time.Now(),
	}
	writeTranscript1349(t, inst, old, 10)
	writeTranscript1349(t, inst, cur, 20)

	inst.UpdateHookStatus(&HookStatus{Status: "running", SessionID: old, Event: "PreToolUse", UpdatedAt: time.Now().Add(-time.Second), Cwd: projDir})
	inst.UpdateHookStatus(&HookStatus{Status: "dead", SessionID: cur, Event: "SessionEnd", UpdatedAt: time.Now(), Cwd: projDir})
	if inst.hookStatus != "dead" {
		t.Fatalf("own-path SessionEnd with transcript dropped: want dead, got %q", inst.hookStatus)
	}
}

// The cold-load read of the hook file must tell a foreign worker's record
// apart for every event, not only SessionEnd: its "running" would otherwise
// seed hookSessionID and bind the worker's id as the conversation.
func TestForeignClaudeHookReason_AnyEvent(t *testing.T) {
	home := isolateHome1729(t)
	projDir := filepath.Join(home, "realproject")
	foreignTmp := filepath.Join(home, "fake-tmpdir", "T", "tmpabc")
	for _, d := range []string{projDir, foreignTmp} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			t.Fatalf("mkdir: %v", err)
		}
	}
	const own = "dddddddd-dddd-dddd-dddd-dddddddddddd"
	const worker = "eeeeeeee-eeee-eeee-eeee-eeeeeeeeeeee"
	inst := &Instance{ID: "inst-cold", ProjectPath: projDir, GroupPath: DefaultGroupPath, Tool: "claude", ClaudeSessionID: own, CreatedAt: time.Now()}
	writeTranscript1349(t, inst, own, 5)

	for _, ev := range []string{"SessionStart", "UserPromptSubmit", "PreToolUse", "Stop", "SessionEnd"} {
		if got := inst.foreignClaudeHookReason(&HookStatus{Status: "running", Event: ev, SessionID: worker, Cwd: foreignTmp}); got != "candidate_cwd_outside_instance_paths" {
			t.Fatalf("%s from a foreign cwd: got %q", ev, got)
		}
		if got := inst.foreignClaudeHookReason(&HookStatus{Status: "running", Event: ev, SessionID: own, Cwd: projDir}); got != "" {
			t.Fatalf("%s from the pane's own session rejected: %q", ev, got)
		}
	}
	if got := inst.foreignClaudeTerminalHookReason(&HookStatus{Status: "running", Event: "PreToolUse", SessionID: worker, Cwd: foreignTmp}); got != "" {
		t.Fatalf("terminal-only helper fired on a non-terminal event: %q", got)
	}
}
