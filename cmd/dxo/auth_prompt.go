package main

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"os"
	"runtime"
	"strings"

	"github.com/GetDexo/dexo/internal/manager"
	"github.com/GetDexo/dexo/internal/secretref"
	"golang.org/x/term"
)

// captureBasicCredential reads from the controlling terminal, never argv,
// environment variables, stdin pipes, or the local service API.
func captureBasicCredential(ctx context.Context) (secretref.Ref, error) {
	return captureCredential(ctx, "HTTP", "-auth-basic")
}

func captureFTPSCredential(ctx context.Context) (secretref.Ref, error) {
	return captureCredential(ctx, "FTPS", "-auth-ftps")
}

func captureCredential(ctx context.Context, protocol, flagName string) (secretref.Ref, error) {
	device := "/dev/tty"
	if runtime.GOOS == "windows" {
		device = "CONIN$"
	}
	tty, err := os.OpenFile(device, os.O_RDWR, 0)
	if err != nil || !term.IsTerminal(int(tty.Fd())) {
		if tty != nil {
			tty.Close()
		}
		return "", fmt.Errorf("interactive terminal required for %s", flagName)
	}
	defer tty.Close()
	if _, err := fmt.Fprintf(tty, "%s username: ", protocol); err != nil {
		return "", err
	}
	reader := bufio.NewReaderSize(tty, 4096)
	username, err := reader.ReadString('\n')
	if err != nil {
		return "", errors.New("could not read username")
	}
	username = strings.TrimSuffix(strings.TrimSuffix(username, "\n"), "\r")
	if _, err := fmt.Fprintf(tty, "%s password: ", protocol); err != nil {
		return "", err
	}
	password, err := term.ReadPassword(int(tty.Fd()))
	fmt.Fprintln(tty)
	if err != nil {
		return "", errors.New("could not read password")
	}
	defer clear(password)
	secret, err := manager.EncodeBasicCredential(username, string(password))
	if err != nil {
		return "", err
	}
	defer clear(secret)
	ref, err := secretref.NativeStore().Put(ctx, secret)
	if err != nil {
		return "", errors.New("native credential vault unavailable or refused the credential")
	}
	return ref, nil
}
