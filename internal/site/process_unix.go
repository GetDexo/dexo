//go:build !windows

package site

import (
	"os/exec"
	"syscall"
)

// Each extractor owns its process group, so cancellation also stops helpers
// such as FFmpeg that inherited the extractor's output handles.
func startExtractor(cmd *exec.Cmd) (stop func(), cleanup func(), err error) {
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	stop = func() {
		if cmd.Process != nil {
			_ = syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL)
		}
	}
	cmd.Cancel = func() error {
		stop()
		return nil
	}
	if err := cmd.Start(); err != nil {
		return nil, nil, err
	}
	return stop, stop, nil
}
