//go:build !windows

package session

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"testing"

	"github.com/gastownhall/gascity/internal/testutil"
)

// writeReapPollerScript installs a stand-in poller executable that records its
// own pid in pidFile and then runs body.
func writeReapPollerScript(t *testing.T, pidFile, body string) string {
	t.Helper()
	exe := filepath.Join(t.TempDir(), "poller")
	script := fmt.Sprintf("#!/bin/sh\necho $$ > %q\n%s\n", pidFile, body)
	if err := os.WriteFile(exe, []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	orig := sessionSubmitPollerExecutable
	sessionSubmitPollerExecutable = func() (string, error) { return exe, nil }
	t.Cleanup(func() { sessionSubmitPollerExecutable = orig })
	return exe
}

func TestEnsureSessionSubmitPollerReapsExitedPoller(t *testing.T) {
	cityPath := t.TempDir()
	scratch := t.TempDir()
	pidFile := filepath.Join(scratch, "child.pid")
	release := filepath.Join(scratch, "release")
	t.Cleanup(func() { _ = os.WriteFile(release, nil, 0o644) })
	writeReapPollerScript(t, pidFile, fmt.Sprintf("i=0; while [ ! -e %q ] && [ $i -lt 600 ]; do sleep 0.05; i=$((i+1)); done", release))

	if err := ensureSessionSubmitPoller(cityPath, "agent", "s-test"); err != nil {
		t.Fatalf("ensureSessionSubmitPoller: %v", err)
	}
	pid := testutil.WaitForPIDFile(t, pidFile)
	if got := testutil.ProcessState(t, pid); got != testutil.ProcessLive {
		t.Fatalf("poller state before release = %s, want live", got)
	}
	if err := os.WriteFile(release, nil, 0o644); err != nil {
		t.Fatal(err)
	}
	testutil.WaitForProcessState(t, pid, testutil.ProcessGone)
}

func TestEnsureSessionSubmitPollerReapsPollerWhenPIDWriteFails(t *testing.T) {
	cityPath := t.TempDir()
	pidFile := filepath.Join(t.TempDir(), "child.pid")
	writeReapPollerScript(t, pidFile, "sleep 30")
	writeErr := errors.New("write nudge poller pid: injected failure")
	recordedPID := 0
	liveWhenRecorded := ""
	original := recordSessionSubmitPollerPID
	t.Cleanup(func() { recordSessionSubmitPollerPID = original })
	recordSessionSubmitPollerPID = func(_ string, pid int) error {
		recordedPID = pid
		liveWhenRecorded = testutil.ProcessState(t, pid)
		return writeErr
	}

	err := ensureSessionSubmitPoller(cityPath, "agent", "s-test")
	if !errors.Is(err, writeErr) {
		t.Fatalf("ensureSessionSubmitPoller error = %v, want the pid write error", err)
	}
	if recordedPID == 0 {
		t.Fatal("the pid recording step never ran")
	}
	if liveWhenRecorded != testutil.ProcessLive {
		t.Fatalf("poller %d state at recording = %s, want live", recordedPID, liveWhenRecorded)
	}
	if got := testutil.ProcessState(t, recordedPID); got != testutil.ProcessGone {
		t.Fatalf("poller %d state right after the failed pid write = %s, want gone", recordedPID, got)
	}
}
