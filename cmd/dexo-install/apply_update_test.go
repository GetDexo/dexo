package main

import (
	"bufio"
	"bytes"
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"
)

func TestApplyUpdateHelper(t *testing.T) {
	if os.Getenv("DEXO_TEST_APPLY") != "1" {
		return
	}
	err := runApplyUpdate([]string{
		"-from", os.Getenv("DEXO_TEST_SOURCE"),
		"-to", os.Getenv("DEXO_TEST_TARGET"),
		"-wait-pid", os.Getenv("DEXO_TEST_PARENT_PID"),
		"-result", os.Getenv("DEXO_TEST_RESULT"),
	})
	if err != nil {
		t.Fatal(err)
	}
}

func TestApplyUpdateWaitsThenInstalls(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	source := fixture(t)
	target := filepath.Join(t.TempDir(), "app")
	result := filepath.Join(t.TempDir(), "result.txt")
	self, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	parent := exec.CommandContext(ctx, self, "-test.run=^TestSleepHelper$")
	parent.Env = append(os.Environ(), "DEXO_TEST_SLEEP=1")
	if err := parent.Start(); err != nil {
		t.Fatal(err)
	}
	helper := exec.CommandContext(ctx, self, "-test.run=^TestApplyUpdateHelper$")
	helper.Env = append(os.Environ(), "DEXO_TEST_APPLY=1", "DEXO_TEST_SOURCE="+source,
		"DEXO_TEST_TARGET="+target, "DEXO_TEST_PARENT_PID="+strconv.Itoa(parent.Process.Pid), "DEXO_TEST_RESULT="+result)
	stdout, err := helper.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	var stderr bytes.Buffer
	helper.Stderr = &stderr
	if err := helper.Start(); err != nil {
		t.Fatal(err)
	}
	ready, err := bufio.NewReader(stdout).ReadString('\n')
	if err != nil || strings.TrimSpace(ready) != "READY" {
		t.Fatalf("helper readiness: %q, %v, stderr: %s", ready, err, stderr.String())
	}
	if _, err := os.Stat(target); !os.IsNotExist(err) {
		t.Fatalf("installation began before parent exited: %v", err)
	}
	if err := parent.Wait(); err != nil {
		t.Fatal(err)
	}
	if err := helper.Wait(); err != nil {
		t.Fatalf("helper: %v, stderr: %s", err, stderr.String())
	}
	if err := verifyInstalled(target); err != nil {
		t.Fatal(err)
	}
	if data, err := os.ReadFile(result); err != nil || string(data) != "installed\n" {
		t.Fatalf("result = %q, %v", data, err)
	}
}
