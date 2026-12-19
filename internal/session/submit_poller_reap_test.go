//go:build !windows

package session

import (
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/gastownhall/gascity/internal/testutil"
)

// writeReapPollerScript installs a stand-in poller executable that records its
// own pid in pidFile and then runs body.
func writeReapPollerScript(t *testing.T, pidFile, body string) {
	t.Helper()
	exe := filepath.Join(t.TempDir(), "poller")
	script := fmt.Sprintf("#!/bin/sh\necho $$ > %q\n%s\n", pidFile, body)
	if err := os.WriteFile(exe, []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	orig := sessionSubmitPollerExecutable
	sessionSubmitPollerExecutable = func() (string, error) { return exe, nil }
	t.Cleanup(func() { sessionSubmitPollerExecutable = orig })
}

func readReapPollerPID(t *testing.T, pidFile string) int {
	t.Helper()
	deadline := time.Now().Add(testutil.ExecRaceTimeout)
	for {
		data, err := os.ReadFile(pidFile)
		if err == nil && strings.HasSuffix(string(data), "\n") {
			pid, convErr := strconv.Atoi(strings.TrimSpace(string(data)))
			if convErr != nil {
				t.Fatalf("poller pid %q: %v", data, convErr)
			}
			return pid
		}
		if time.Now().After(deadline) {
			t.Fatalf("poller did not record its pid in %s", pidFile)
		}
		time.Sleep(10 * time.Millisecond)
	}
}

func TestEnsureSessionSubmitPollerReapsExitedPoller(t *testing.T) {
	cityPath := t.TempDir()
	scratch := t.TempDir()
	pidFile := filepath.Join(scratch, "child.pid")
	release := filepath.Join(scratch, "release")
	writeReapPollerScript(t, pidFile, fmt.Sprintf("while [ ! -e %q ]; do sleep 0.05; done", release))

	if err := ensureSessionSubmitPoller(cityPath, "agent", "s-test"); err != nil {
		t.Fatalf("ensureSessionSubmitPoller: %v", err)
	}
	pid := readReapPollerPID(t, pidFile)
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
	writeReapPollerScript(t, pidFile, "sleep 30")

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

	before := testutil.ZombieChildPIDs(t)
	if err := ensureSessionSubmitPoller(cityPath, "agent", "s-test"); err == nil {
		t.Fatal("ensureSessionSubmitPoller succeeded, want pid write error")
	}
	time.Sleep(500 * time.Millisecond)
	for pid := range testutil.ZombieChildPIDs(t) {
		if !before[pid] {
			t.Fatalf("poller child %d is a zombie after the failed pid write", pid)
		}
	}
}
