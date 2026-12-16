package main

import (
	"os"
	"os/exec"
	"testing"
	"time"
)

func TestSleepHelper(t *testing.T) {
	if os.Getenv("DEXO_TEST_SLEEP") == "1" {
		time.Sleep(500 * time.Millisecond)
	}
}

func TestParentWaiter(t *testing.T) {
	self, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	command := exec.Command(self, "-test.run=^TestSleepHelper$")
	command.Env = append(os.Environ(), "DEXO_TEST_SLEEP=1")
	if err := command.Start(); err != nil {
		t.Fatal(err)
	}
	wait, err := parentWaiter(command.Process.Pid)
	if err != nil {
		t.Fatal(err)
	}
	// Reap the child separately; POSIX kill(0) observes zombies as alive.
	go func() { _ = command.Wait() }()
	start := time.Now()
	if err := wait(); err != nil {
		t.Fatal(err)
	}
	if time.Since(start) < 100*time.Millisecond {
		t.Fatal("returned before the parent process exited")
	}
}
