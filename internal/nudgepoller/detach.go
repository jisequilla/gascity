package nudgepoller

import "os/exec"

// StartDetached starts cmd, records its pid through recordPID, and reaps
// cmd in the background once it exits, so a poller that outlives this call
// never lingers as a zombie of the starting process. When recordPID fails
// the child is killed and waited on before the error is returned.
func StartDetached(cmd *exec.Cmd, recordPID func(pid int) error) error {
	if err := cmd.Start(); err != nil {
		return err
	}
	if err := recordPID(cmd.Process.Pid); err != nil {
		_ = cmd.Process.Kill()
		_ = cmd.Wait()
		return err
	}
	go func() { _ = cmd.Wait() }()
	return nil
}
