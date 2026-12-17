//go:build windows

package site

import (
	"os/exec"
	"sync"
	"unsafe"

	"golang.org/x/sys/windows"
)

// A private Job Object contains the extractor and its helper processes. Its
// handle is held for the command's lifetime and closed after Wait.
func startExtractor(cmd *exec.Cmd) (stop func(), cleanup func(), err error) {
	job, err := windows.CreateJobObject(nil, nil)
	if err != nil {
		return nil, nil, err
	}
	var info windows.JOBOBJECT_EXTENDED_LIMIT_INFORMATION
	info.BasicLimitInformation.LimitFlags = windows.JOB_OBJECT_LIMIT_KILL_ON_JOB_CLOSE
	if _, err = windows.SetInformationJobObject(job, windows.JobObjectExtendedLimitInformation,
		uintptr(unsafe.Pointer(&info)), uint32(unsafe.Sizeof(info))); err != nil {
		windows.CloseHandle(job)
		return nil, nil, err
	}
	ready := make(chan struct{})
	var once sync.Once
	cleanup = func() { once.Do(func() { windows.CloseHandle(job) }) }
	stop = func() {
		<-ready
		_ = windows.TerminateJobObject(job, 1)
	}
	cmd.Cancel = func() error { stop(); return nil }
	if err = cmd.Start(); err != nil {
		close(ready)
		cleanup()
		return nil, nil, err
	}
	process, err := windows.OpenProcess(windows.PROCESS_SET_QUOTA|windows.PROCESS_TERMINATE, false, uint32(cmd.Process.Pid))
	if err == nil {
		err = windows.AssignProcessToJobObject(job, process)
		windows.CloseHandle(process)
	}
	close(ready)
	if err != nil {
		_ = cmd.Process.Kill()
		_ = cmd.Wait()
		cleanup()
		return nil, nil, err
	}
	return stop, cleanup, nil
}
