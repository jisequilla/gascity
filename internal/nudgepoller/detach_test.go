//go:build !windows

package nudgepoller

import (
	"errors"
	"os/exec"
	"syscall"
	"testing"

	"github.com/gastownhall/gascity/internal/testutil"
)

func TestStartDetachedReapsExitedChild(t *testing.T) {
	pid := 0
	err := StartDetached(exec.Command("sh", "-c", "exit 0"), func(p int) error { pid = p; return nil })
	if err != nil {
		t.Fatalf("StartDetached: %v", err)
	}
	if pid == 0 {
		t.Fatal("recordPID was not called")
	}
	testutil.WaitForProcessState(t, pid, testutil.ProcessGone)
}

func TestStartDetachedChildOutlivesCall(t *testing.T) {
	pid := 0
	err := StartDetached(exec.Command("sleep", "30"), func(p int) error { pid = p; return nil })
	if err != nil {
		t.Fatalf("StartDetached: %v", err)
	}
	t.Cleanup(func() { _ = syscall.Kill(pid, syscall.SIGKILL) })
	if got := testutil.ProcessState(t, pid); got != testutil.ProcessLive {
		t.Fatalf("child state after return = %s, want live", got)
	}
	if err := syscall.Kill(pid, syscall.SIGKILL); err != nil {
		t.Fatal(err)
	}
	testutil.WaitForProcessState(t, pid, testutil.ProcessGone)
}

func TestStartDetachedRecordErrorKillsAndReapsChild(t *testing.T) {
	pid := 0
	want := errors.New("pidfile write failed")
	err := StartDetached(exec.Command("sleep", "30"), func(p int) error { pid = p; return want })
	if !errors.Is(err, want) {
		t.Fatalf("err = %v, want %v", err, want)
	}
	if got := testutil.ProcessState(t, pid); got != testutil.ProcessGone {
		t.Fatalf("child state = %s, want gone", got)
	}
}

func TestStartDetachedStartErrorSkipsRecord(t *testing.T) {
	called := false
	err := StartDetached(exec.Command("/nonexistent/poller-binary"), func(int) error { called = true; return nil })
	if err == nil {
		t.Fatal("want start error")
	}
	if called {
		t.Fatal("recordPID called after Start failed")
	}
}
