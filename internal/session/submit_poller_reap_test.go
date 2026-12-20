//go:build !windows

package session

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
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
	if os.Geteuid() == 0 {
		t.Skip("directory permissions do not bind root")
	}
	cityPath := t.TempDir()
	scratch := t.TempDir()
	pidFile := filepath.Join(scratch, "child.pid")
	exe := writeReapPollerScript(t, pidFile, "sleep 30")

	pidPath := sessionSubmitPollerPIDPath(cityPath, "s-test", "agent")
	pidDir := filepath.Dir(pidPath)
	if err := os.MkdirAll(pidDir, 0o755); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{pidPath + ".lock", sessionSubmitPollerLogPath(cityPath, "s-test", "agent")} {
		if err := os.WriteFile(name, nil, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.Chmod(pidDir, 0o555); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(pidDir, 0o755) })

	zombiesBefore := testutil.ZombieChildPIDs(t)
	err := ensureSessionSubmitPoller(cityPath, "agent", "s-test")
	if err == nil || !strings.Contains(err.Error(), "write nudge poller pid") {
		t.Fatalf("ensureSessionSubmitPoller error = %v, want the pid write error", err)
	}
	if left := testutil.LiveChildPIDsMatching(t, exe); len(left) != 0 {
		t.Fatalf("poller child still running after the failed pid write: %v", left)
	}
	for pid := range testutil.ZombieChildPIDs(t) {
		if !zombiesBefore[pid] {
			t.Fatalf("poller child %d is an unreaped zombie after the failed pid write", pid)
		}
	}
}
