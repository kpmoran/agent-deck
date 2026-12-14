package web

import (
	"testing"
	"time"

	"github.com/asheshgoplani/agent-deck/internal/session"
)

// A headless `claude -p` worker spawned by a tool call inside the pane
// inherits the instance id and writes its own lifecycle into the hook file.
// Its SessionEnd ("dead") must not read as error on the web, nor its Stop
// ("waiting") as a finished turn: the pane's agent is still running.
func TestRefreshSnapshotHookStatuses_ForeignWorkerHookIsIgnored(t *testing.T) {
	t.Parallel()
	now := time.Date(2026, 12, 10, 6, 0, 0, 0, time.UTC)
	for _, tc := range []struct{ status, event string }{{"dead", "SessionEnd"}, {"waiting", "Stop"}, {"running", "UserPromptSubmit"}} {
		hooks := map[string]*session.HookStatus{
			"sess-A": {
				Status:    tc.status,
				Event:     tc.event,
				SessionID: "eeeeeeee-eeee-eeee-eeee-eeeeeeeeeeee",
				Cwd:       "/private/var/folders/xx/T/tmp9pxz1dzz",
				UpdatedAt: now.Add(-2 * time.Second),
			},
		}
		snap := snapshotWithSession("sess-A", "claude", session.StatusRunning)
		snap.Items[0].Session.ProjectPath = "/Users/someone/project"
		snap.Items[0].Session.ClaudeSessionID = "dddddddd-dddd-dddd-dddd-dddddddddddd"
		refreshSnapshotHookStatusesAt(snap, hooks, now)
		if got := snap.Items[0].Session.Status; got != session.StatusRunning {
			t.Fatalf("foreign worker's %s/%s hook changed the status: got %q want %q", tc.status, tc.event, got, session.StatusRunning)
		}
	}
}

// The pane's own SessionEnd still reads as error, and a worker that ran
// inside the project tree is not told apart by cwd alone.
func TestRefreshSnapshotHookStatuses_OwnDeadHookStillCounts(t *testing.T) {
	t.Parallel()
	now := time.Date(2026, 12, 10, 6, 0, 0, 0, time.UTC)
	hooks := map[string]*session.HookStatus{
		"sess-A": {
			Status:    "dead",
			Event:     "SessionEnd",
			SessionID: "dddddddd-dddd-dddd-dddd-dddddddddddd",
			Cwd:       "/Users/someone/project/sub",
			UpdatedAt: now.Add(-2 * time.Second),
		},
	}
	snap := snapshotWithSession("sess-A", "claude", session.StatusRunning)
	snap.Items[0].Session.ProjectPath = "/Users/someone/project"
	snap.Items[0].Session.ClaudeSessionID = "dddddddd-dddd-dddd-dddd-dddddddddddd"
	refreshSnapshotHookStatusesAt(snap, hooks, now)
	if got := snap.Items[0].Session.Status; got != session.StatusError {
		t.Fatalf("own SessionEnd dropped: got %q want %q", got, session.StatusError)
	}
}
