//go:build !windows

package sftptransfer

import (
	"errors"
	"io"
	"net"
	"os"
	"time"
)

func dialAgent() (io.ReadWriteCloser, error) {
	socket := os.Getenv("SSH_AUTH_SOCK")
	if socket == "" {
		return nil, errors.New("SSH_AUTH_SOCK is unset; start an SSH agent and add a key")
	}
	return net.DialTimeout("unix", socket, 10*time.Second)
}
