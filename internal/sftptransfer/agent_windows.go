//go:build windows

package sftptransfer

import (
	"errors"
	"io"
	"os"
	"strings"
)

const defaultWindowsAgent = `\\.\pipe\openssh-ssh-agent`

func dialAgent() (io.ReadWriteCloser, error) {
	pipe := os.Getenv("SSH_AUTH_SOCK")
	if pipe == "" {
		pipe = defaultWindowsAgent
	}
	if !strings.HasPrefix(strings.ToLower(pipe), `\\.\pipe\`) {
		return nil, errors.New("Windows SSH_AUTH_SOCK must name a local named pipe")
	}
	return os.OpenFile(pipe, os.O_RDWR, 0)
}
