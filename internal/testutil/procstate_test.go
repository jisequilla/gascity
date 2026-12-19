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
