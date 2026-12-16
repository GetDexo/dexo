package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"runtime"
)

type componentStatus struct {
	State    string `json:"state"`
	Expected bool   `json:"expected,omitempty"`
	Detail   string `json:"detail,omitempty"`
}

type installStatus struct {
	Target    string                     `json:"target"`
	Files     componentStatus            `json:"files"`
	Desktop   componentStatus            `json:"desktop"`
	Autostart componentStatus            `json:"autostart"`
	Browsers  map[string]componentStatus `json:"browsers"`
}

func collectStatus(target string) (installStatus, error) {
	var err error
	target, err = filepath.Abs(target)
	if err != nil {
		return installStatus{}, err
	}
	result := installStatus{Target: target, Browsers: make(map[string]componentStatus, 3)}
	var installed receipt
	info, err := os.Lstat(target)
	switch {
	case errors.Is(err, os.ErrNotExist):
		result.Files.State = "not_installed"
	case err != nil:
		result.Files = componentStatus{State: "error", Detail: err.Error()}
	case !info.IsDir() || info.Mode()&os.ModeSymlink != 0:
		result.Files = componentStatus{State: "foreign", Detail: "installation path is not a directory"}
	default:
		installed, err = readReceipt(target)
		if err != nil || installed.Format != 1 || len(installed.Files) == 0 {
			result.Files = componentStatus{State: "foreign", Detail: "no recognized installation receipt"}
		} else if err := verifyInstalled(target); err != nil {
			result.Files = componentStatus{State: "modified", Detail: err.Error()}
		} else {
			result.Files.State = "ok"
		}
	}
	result.Desktop = desktopStatus(target, installed.Desktop)
	result.Autostart = autostartStatus(target, installed.Autostart)
	for _, browser := range []string{"chrome", "edge", "firefox"} {
		result.Browsers[browser] = browserStatus(target, browser)
	}
	return result, nil
}

func filePresence(path string) (bool, error) {
	_, err := os.Lstat(path)
	if errors.Is(err, os.ErrNotExist) {
		return false, nil
	}
	return err == nil, err
}

func desktopStatus(target string, expected bool) componentStatus {
	spec, err := desktopSpec(target, runtime.GOOS)
	if err != nil {
		return componentStatus{State: "error", Expected: expected, Detail: err.Error()}
	}
	present, err := filePresence(spec.path)
	if err != nil {
		return componentStatus{State: "error", Expected: expected, Detail: err.Error()}
	}
	if !present {
		return absentStatus(expected)
	}
	if err := verifyDesktopLauncher(target, runtime.GOOS); err != nil {
		return ownershipFailure(expected, err)
	}
	return componentStatus{State: "ok", Expected: expected}
}

func autostartStatus(target string, expected bool) componentStatus {
	if runtime.GOOS == "windows" {
		value, present, err := readWindowsAutostart()
		if err != nil {
			return componentStatus{State: "error", Expected: expected, Detail: err.Error()}
		}
		if !present {
			return absentStatus(expected)
		}
		want, err := windowsRunCommand(target)
		if err != nil {
			return componentStatus{State: "error", Expected: expected, Detail: err.Error()}
		}
		if value != want {
			return ownershipFailure(expected, errors.New("Run value points to another command"))
		}
		return componentStatus{State: "ok", Expected: expected}
	}
	spec, err := autostartFor(target, runtime.GOOS)
	if err != nil {
		return componentStatus{State: "error", Expected: expected, Detail: err.Error()}
	}
	present, err := filePresence(spec.path)
	if err != nil {
		return componentStatus{State: "error", Expected: expected, Detail: err.Error()}
	}
	if !present {
		return absentStatus(expected)
	}
	if err := verifyAutostart(target, runtime.GOOS); err != nil {
		return ownershipFailure(expected, err)
	}
	return componentStatus{State: "ok", Expected: expected}
}

func absentStatus(expected bool) componentStatus {
	if expected {
		return componentStatus{State: "missing", Expected: true}
	}
	return componentStatus{State: "absent"}
}

func ownershipFailure(expected bool, err error) componentStatus {
	state := "foreign"
	if expected {
		state = "modified"
	}
	return componentStatus{State: state, Expected: expected, Detail: err.Error()}
}

func browserStatus(target, browser string) componentStatus {
	manifest, err := hostManifestPath(browser)
	if err != nil {
		return componentStatus{State: "error", Detail: err.Error()}
	}
	present, err := filePresence(manifest)
	if err != nil {
		return componentStatus{State: "error", Detail: err.Error()}
	}
	if runtime.GOOS == "windows" {
		value, registered, err := readWindowsHostRegistration(browser)
		if err != nil {
			return componentStatus{State: "error", Detail: err.Error()}
		}
		if registered && !samePath(value, manifest) {
			return componentStatus{State: "foreign", Detail: "registry points to another manifest"}
		}
		if present != registered {
			return componentStatus{State: "incomplete", Detail: "manifest and registry entry do not both exist"}
		}
	}
	if !present {
		return componentStatus{State: "absent"}
	}
	info, err := os.Lstat(manifest)
	if err != nil {
		return componentStatus{State: "error", Detail: err.Error()}
	}
	if !info.Mode().IsRegular() {
		return componentStatus{State: "foreign", Detail: "manifest is not a regular file"}
	}
	data, err := os.ReadFile(manifest)
	if err != nil {
		return componentStatus{State: "error", Detail: err.Error()}
	}
	var value struct {
		Name string `json:"name"`
		Path string `json:"path"`
		Type string `json:"type"`
	}
	if err := json.Unmarshal(data, &value); err != nil || value.Name != "net.getdexo.bridge" || value.Type != "stdio" || !samePath(value.Path, filepath.Join(target, program("dexo-native-host"))) {
		return componentStatus{State: "foreign", Detail: "manifest is unreadable or points to another host"}
	}
	return componentStatus{State: "ok"}
}

func printStatus(out io.Writer, status installStatus, jsonOutput bool) error {
	if jsonOutput {
		encoder := json.NewEncoder(out)
		encoder.SetIndent("", "  ")
		return encoder.Encode(status)
	}
	if _, err := fmt.Fprintf(out, "Installation: %s\n", status.Target); err != nil {
		return err
	}
	for _, item := range []struct {
		name  string
		check componentStatus
	}{
		{"Files", status.Files}, {"Desktop", status.Desktop}, {"Autostart", status.Autostart},
		{"Chrome", status.Browsers["chrome"]}, {"Edge", status.Browsers["edge"]}, {"Firefox", status.Browsers["firefox"]},
	} {
		if _, err := fmt.Fprintf(out, "%-10s %s", item.name+":", item.check.State); err != nil {
			return err
		}
		if item.check.Detail != "" {
			if _, err := fmt.Fprintf(out, " (%s)", item.check.Detail); err != nil {
				return err
			}
		}
		if _, err := fmt.Fprintln(out); err != nil {
			return err
		}
	}
	return nil
}
