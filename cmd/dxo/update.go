package main

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"time"

	"github.com/GetDexo/dexo/internal/manager"
	"github.com/GetDexo/dexo/internal/updatecheck"
	"github.com/GetDexo/dexo/internal/updateprepare"
)

func runUpdate(ctx context.Context, args []string, out io.Writer, check func(context.Context, string) (updatecheck.Result, error)) error {
	if len(args) == 0 {
		return errors.New("usage: dxo update check [-json] | prepare [-dir DIR] | install [-dir DIR] [-to DIR]")
	}
	if args[0] == "prepare" || args[0] == "install" {
		action := args[0]
		f := flag.NewFlagSet("update "+action, flag.ContinueOnError)
		f.SetOutput(io.Discard)
		dir := f.String("dir", "", "parent directory for the verified release")
		to := f.String("to", "", "managed installation directory")
		if err := f.Parse(args[1:]); err != nil || f.NArg() != 0 {
			return errors.New("usage: dxo update prepare [-dir DIR] | install [-dir DIR] [-to DIR]")
		}
		if action == "prepare" && *to != "" {
			return errors.New("-to is only available with update install")
		}
		if action == "install" {
			if err := requireStoppedService(ctx); err != nil {
				return err
			}
		}
		latest, err := check(ctx, version)
		if err != nil {
			return err
		}
		if latest.Status == "up_to_date" || latest.Status == "ahead" {
			return fmt.Errorf("no newer public release than %s", version)
		}
		if action == "install" && latest.Status != "update_available" {
			return errors.New("automatic update installation requires a versioned older build; use update prepare for development builds")
		}
		prepared, err := updateprepare.Prepare(ctx, latest.LatestVersion, *dir, nil)
		if err != nil {
			return err
		}
		if action == "install" {
			return launchUpdateInstaller(prepared, *to, out)
		}
		command := shellQuote(prepared.Installer) + " install -from " + shellQuote(prepared.Directory)
		if runtime.GOOS == "windows" {
			command = "& " + powershellQuote(prepared.Installer) + " install -from " + powershellQuote(prepared.Directory)
		}
		_, err = fmt.Fprintf(out, "Verified Dexo %s at %s\nStop the service with dxo shutdown, then run:\n%s\n", prepared.Version, prepared.Directory, command)
		return err
	}
	if args[0] != "check" {
		return errors.New("usage: dxo update check [-json] | prepare [-dir DIR] | install [-dir DIR] [-to DIR]")
	}
	f := flag.NewFlagSet("update check", flag.ContinueOnError)
	f.SetOutput(io.Discard)
	jsonOutput := f.Bool("json", false, "print JSON")
	if err := f.Parse(args[1:]); err != nil || f.NArg() != 0 {
		return errors.New("usage: dxo update check [-json]")
	}
	result, err := check(ctx, version)
	if err != nil {
		return err
	}
	if *jsonOutput {
		return json.NewEncoder(out).Encode(result)
	}
	switch result.Status {
	case "update_available":
		_, err = fmt.Fprintf(out, "Dexo %s is available (installed %s).\n%s\n", result.LatestVersion, result.CurrentVersion, result.ReleaseURL)
	case "up_to_date":
		_, err = fmt.Fprintf(out, "Dexo %s is up to date.\n", result.CurrentVersion)
	case "ahead":
		_, err = fmt.Fprintf(out, "Installed Dexo %s is newer than the latest public release %s.\n", result.CurrentVersion, result.LatestVersion)
	case "unknown":
		_, err = fmt.Fprintf(out, "Installed build %s cannot be compared with the latest public release %s.\n%s\n", result.CurrentVersion, result.LatestVersion, result.ReleaseURL)
	default:
		return errors.New("invalid update check result")
	}
	return err
}

func installedTarget() (string, error) {
	self, err := os.Executable()
	if err != nil {
		return "", err
	}
	self, err = filepath.EvalSymlinks(self)
	if err != nil {
		return "", err
	}
	return filepath.Dir(self), nil
}

func requireManagedInstall() error {
	target, err := installedTarget()
	if err != nil {
		return err
	}
	marker, err := os.Lstat(filepath.Join(target, ".dexo-install.json"))
	if err != nil || !marker.Mode().IsRegular() {
		return errors.New("in-app update requires a helper-managed Dexo installation; use Homebrew, Scoop, or your original installation method")
	}
	return nil
}

func requireStoppedService(ctx context.Context) error {
	dir, err := stateDir()
	if err != nil {
		return err
	}
	if _, err := os.Stat(filepath.Join(dir, "token")); errors.Is(err, os.ErrNotExist) {
		return nil
	} else if err != nil {
		return err
	}
	token, err := manager.Token(dir)
	if err != nil {
		return err
	}
	ready, err := serviceReady(ctx, token)
	if err != nil {
		return err
	}
	if ready {
		return errors.New("stop the Dexo service with dxo shutdown before installing an update")
	}
	return nil
}

func launchUpdateInstaller(prepared updateprepare.Prepared, target string, out io.Writer) error {
	result, err := startUpdateInstaller(prepared, target)
	if err != nil {
		return err
	}
	_, err = fmt.Fprintf(out, "Verified Dexo %s. The updater will replace %s after this command exits.\nCheck %s for the result.\n", prepared.Version, result.Target, result.Path)
	return err
}

type updateInstallerResult struct {
	Path   string
	Target string
}

func startUpdateInstaller(prepared updateprepare.Prepared, target string) (updateInstallerResult, error) {
	if target == "" {
		var err error
		target, err = installedTarget()
		if err != nil {
			return updateInstallerResult{}, err
		}
	}
	target, err := filepath.Abs(target)
	if err != nil {
		return updateInstallerResult{}, err
	}
	// The verified new installer lives outside the target. On Windows the
	// parent CLI must exit before this child replaces the old executables.
	result := filepath.Join(filepath.Dir(prepared.Directory), "update-result.txt")
	cmd := exec.Command(prepared.Installer, "apply-update", "-from", prepared.Directory, "-to", target, "-wait-pid", strconv.Itoa(os.Getpid()), "-result", result)
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		return updateInstallerResult{}, err
	}
	log, err := os.OpenFile(filepath.Join(filepath.Dir(prepared.Directory), "update-log.txt"), os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
	if err != nil {
		return updateInstallerResult{}, err
	}
	cmd.Stderr = log
	if err := cmd.Start(); err != nil {
		_ = log.Close()
		return updateInstallerResult{}, err
	}
	readyCh := make(chan string, 1)
	go func() {
		line, _ := bufio.NewReader(stdout).ReadString('\n')
		readyCh <- line
	}()
	ready := ""
	select {
	case ready = <-readyCh:
	case <-time.After(10 * time.Second):
		_ = cmd.Process.Kill()
	}
	if strings.TrimSpace(ready) != "READY" {
		_ = cmd.Wait()
		_ = log.Close()
		return updateInstallerResult{}, errors.New("update helper did not start; inspect update-log.txt in the prepared directory")
	}
	_ = cmd.Process.Release()
	_ = log.Close()
	return updateInstallerResult{Path: result, Target: target}, nil
}

func shellQuote(value string) string {
	return "'" + strings.ReplaceAll(value, "'", "'\"'\"'") + "'"
}

func powershellQuote(value string) string {
	return "'" + strings.ReplaceAll(value, "'", "''") + "'"
}
