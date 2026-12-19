//go:build !windows

package main

import (
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/gastownhall/gascity/internal/testutil"
)

// liftNudgePollerTestBinaryGuard lets ensureNudgePoller re-execute this test
// binary while the environment spy variable is set: TestMain turns that child
// into the spy, which exits before any test runs.
func liftNudgePollerTestBinaryGuard(t *testing.T) {
	t.Helper()
	guard := nudgePollerIsGoTestExecutable
	t.Cleanup(func() { nudgePollerIsGoTestExecutable = guard })
	nudgePollerIsGoTestExecutable = func(path string) bool {
		return os.Getenv(productMetricsDirectChildEnvSpyPath) == "" && guard(path)
	}
}

func TestEnsureNudgePollerReapsExitedPoller(t *testing.T) {
	liftNudgePollerTestBinaryGuard(t)
	cityPath := t.TempDir()
	captureProductMetricsDirectChildEnv(t, func() error {
		return ensureNudgePoller(cityPath, "worker", "session-worker")
	})
	data, err := os.ReadFile(nudgePollerPIDPath(cityPath, "session-worker", "worker"))
	if err != nil {
		t.Fatalf("read poller pidfile: %v", err)
	}
	pid, err := strconv.Atoi(strings.TrimSpace(string(data)))
	if err != nil {
		t.Fatalf("poller pid %q: %v", data, err)
	}
	testutil.WaitForProcessState(t, pid, testutil.ProcessGone)
}

func TestEnsureNudgePollerReapsPollerWhenPIDWriteFails(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("directory permissions do not bind root")
	}
	liftNudgePollerTestBinaryGuard(t)
	t.Setenv(productMetricsDirectChildEnvSpyPath, filepath.Join(t.TempDir(), "child.env"))
	cityPath := t.TempDir()
	pidPath := nudgePollerPIDPath(cityPath, "session-worker", "worker")
	pidDir := filepath.Dir(pidPath)
	if err := os.MkdirAll(pidDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(pidPath+".lock", nil, 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(pidDir, 0o555); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(pidDir, 0o755) })

	before := testutil.ZombieChildPIDs(t)
	if err := ensureNudgePoller(cityPath, "worker", "session-worker"); err == nil {
		t.Fatal("ensureNudgePoller succeeded, want pid write error")
	}
	time.Sleep(500 * time.Millisecond)
	for pid := range testutil.ZombieChildPIDs(t) {
		if !before[pid] {
			t.Fatalf("poller child %d is a zombie after the failed pid write", pid)
		}
	}
}

func TestNudgePollerCommandWaitReturnsWhenOnlyPollerExits(t *testing.T) {
	scratch := t.TempDir()
	grandchildPID := filepath.Join(scratch, "grandchild.pid")
	exe := filepath.Join(scratch, "poller")
	script := fmt.Sprintf("#!/bin/sh\nsleep 30 &\necho $! > %q\nexit 0\n", grandchildPID)
	if err := os.WriteFile(exe, []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if data, err := os.ReadFile(grandchildPID); err == nil {
			if pid, convErr := strconv.Atoi(strings.TrimSpace(string(data))); convErr == nil {
				_ = syscall.Kill(pid, syscall.SIGKILL)
			}
		}
	})

	cmd := newNudgePollerCommand(exe, []string{"PATH=/usr/bin:/bin"}, "/city", "worker", "mayor")
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	done := make(chan error, 1)
	go func() { done <- cmd.Wait() }()
	select {
	case <-done:
	case <-time.After(testutil.ExecRaceTimeout):
		t.Fatal("Wait did not return after the poller exited: a grandchild holding the poller's stdout blocks it")
	}
}
