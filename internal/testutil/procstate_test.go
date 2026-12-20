//go:build !windows

package testutil

import (
	"os/exec"
	"testing"
)

func TestProcessStateObservesZombieWithoutReaping(t *testing.T) {
	cmd := exec.Command("sleep", "30")
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	pid := cmd.Process.Pid
	t.Cleanup(func() { _ = cmd.Process.Kill(); _ = cmd.Wait() })

	if got := ProcessState(t, pid); got != ProcessLive {
		t.Fatalf("running child state = %s, want %s", got, ProcessLive)
	}
	if err := cmd.Process.Kill(); err != nil {
		t.Fatal(err)
	}
	WaitForProcessState(t, pid, ProcessZombie)
	if got := ProcessState(t, pid); got != ProcessZombie {
		t.Fatalf("observing a zombie reaped it: state = %s", got)
	}
	_ = cmd.Wait()
	if got := ProcessState(t, pid); got != ProcessGone {
		t.Fatalf("waited child state = %s, want %s", got, ProcessGone)
	}
}

func TestLiveChildPIDsMatchingSeesOnlyLiveMatchingChildren(t *testing.T) {
	cmd := exec.Command("sleep", "31337")
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	pid := cmd.Process.Pid
	t.Cleanup(func() { _ = cmd.Process.Kill(); _ = cmd.Wait() })

	if got := LiveChildPIDsMatching(t, "sleep 31337"); len(got) != 1 || got[0] != pid {
		t.Fatalf("matching live children = %v, want [%d]", got, pid)
	}
	if got := LiveChildPIDsMatching(t, "no-such-marker-31337"); len(got) != 0 {
		t.Fatalf("unrelated marker matched %v", got)
	}
	if err := cmd.Process.Kill(); err != nil {
		t.Fatal(err)
	}
	WaitForProcessState(t, pid, ProcessZombie)
	if got := LiveChildPIDsMatching(t, "sleep 31337"); len(got) != 0 {
		t.Fatalf("zombie listed as live: %v", got)
	}
	_ = cmd.Wait()
}
