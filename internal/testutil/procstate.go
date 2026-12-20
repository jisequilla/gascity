//go:build !windows

package testutil

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
	"strconv"
	"strings"
	"testing"
	"time"
)

// Process states reported by ProcessState.
const (
	// ProcessLive is a process that has not exited.
	ProcessLive = "live"
	// ProcessZombie is an exited child nobody has waited on.
	ProcessZombie = "zombie"
	// ProcessGone is a process that was reaped or never existed.
	ProcessGone = "gone"
)

const processStatePollInterval = 20 * time.Millisecond

// ProcessState reports the state of pid without consuming it: ProcessZombie
// for an exited child nobody has waited on, ProcessGone once it is reaped or
// never existed, ProcessLive otherwise. It reads ps(1), never wait4, so
// observing a zombie does not reap it.
func ProcessState(t testing.TB, pid int) string {
	t.Helper()
	out, err := exec.Command("ps", "-o", "stat=", "-p", strconv.Itoa(pid)).Output()
	state := strings.TrimSpace(string(out))
	if err != nil {
		var exitErr *exec.ExitError
		if errors.As(err, &exitErr) && exitErr.ExitCode() == 1 && state == "" {
			return ProcessGone
		}
		t.Fatalf("ps -o stat= -p %d: %v", pid, err)
	}
	if strings.HasPrefix(state, "Z") {
		return ProcessZombie
	}
	return ProcessLive
}

// WaitForProcessState polls ProcessState until pid reports want, and fails the
// test with the last observed state after ExecRaceTimeout.
func WaitForProcessState(t testing.TB, pid int, want string) {
	t.Helper()
	deadline := time.Now().Add(ExecRaceTimeout)
	for {
		got := ProcessState(t, pid)
		if got == want {
			return
		}
		if time.Now().After(deadline) {
			t.Fatalf("pid %d is %s after %s, want %s", pid, got, ExecRaceTimeout, want)
		}
		time.Sleep(processStatePollInterval)
	}
}

// ZombieChildPIDs lists the children of this process that have exited and not
// been waited on. It reads ps(1), so listing them does not reap them.
func ZombieChildPIDs(t testing.TB) map[int]bool {
	t.Helper()
	out, err := exec.Command("ps", "-axo", "pid=,ppid=,stat=").Output()
	if err != nil {
		t.Fatalf("ps -axo pid=,ppid=,stat=: %v", err)
	}
	zombies := map[int]bool{}
	for _, line := range strings.Split(string(out), "\n") {
		fields := strings.Fields(line)
		if len(fields) != 3 || !strings.HasPrefix(fields[2], "Z") {
			continue
		}
		pid, pidErr := strconv.Atoi(fields[0])
		ppid, ppidErr := strconv.Atoi(fields[1])
		if pidErr == nil && ppidErr == nil && ppid == os.Getpid() {
			zombies[pid] = true
		}
	}
	return zombies
}

// LiveChildPIDsMatching lists the children of this process that have not
// exited and whose command line contains marker. A zombie's command line is
// gone, so it never matches: use ZombieChildPIDs for those. It reads ps(1).
func LiveChildPIDsMatching(t testing.TB, marker string) []int {
	t.Helper()
	out, err := exec.Command("ps", "-axo", "pid=,ppid=,stat=,command=").Output()
	if err != nil {
		t.Fatalf("ps -axo pid=,ppid=,stat=,command=: %v", err)
	}
	var pids []int
	for _, line := range strings.Split(string(out), "\n") {
		fields := strings.Fields(line)
		if len(fields) < 4 || strings.HasPrefix(fields[2], "Z") || !strings.Contains(line, marker) {
			continue
		}
		pid, pidErr := strconv.Atoi(fields[0])
		ppid, ppidErr := strconv.Atoi(fields[1])
		if pidErr == nil && ppidErr == nil && ppid == os.Getpid() {
			pids = append(pids, pid)
		}
	}
	return pids
}

// WaitForPIDFile polls path until it holds a complete newline-terminated pid
// and returns it, failing the test after ExecRaceTimeout.
func WaitForPIDFile(t testing.TB, path string) int {
	t.Helper()
	deadline := time.Now().Add(ExecRaceTimeout)
	for {
		data, err := os.ReadFile(path)
		if err == nil && strings.HasSuffix(string(data), "\n") {
			pid, convErr := strconv.Atoi(strings.TrimSpace(string(data)))
			if convErr != nil {
				t.Fatalf("%s holds %q: %v", path, data, convErr)
			}
			return pid
		}
		if time.Now().After(deadline) {
			t.Fatal(fmt.Sprintf("no pid recorded in %s after %s", path, ExecRaceTimeout))
		}
		time.Sleep(processStatePollInterval)
	}
}
