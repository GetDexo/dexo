// dexo-host-install registers the Dexo native messaging host for the current user.
package main

import (
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
)

const hostName = "net.getdexo.bridge"

type hostManifest struct {
	Name              string   `json:"name"`
	Description       string   `json:"description"`
	Path              string   `json:"path"`
	Type              string   `json:"type"`
	AllowedOrigins    []string `json:"allowed_origins,omitempty"`
	AllowedExtensions []string `json:"allowed_extensions,omitempty"`
}

func main() {
	host := flag.String("host", "", "absolute path to dexo-native-host binary")
	chrome := flag.String("chrome-id", "", "installed Chrome extension ID")
	edge := flag.String("edge-id", "", "installed Edge extension ID")
	firefox := flag.Bool("firefox", false, "register Firefox extension")
	flag.Parse()
	if err := install(*host, *chrome, *edge, *firefox); err != nil {
		fmt.Fprintln(os.Stderr, "dexo host install:", err)
		os.Exit(1)
	}
}

func install(host, chromeID, edgeID string, firefox bool) error {
	if host == "" || (chromeID == "" && edgeID == "" && !firefox) {
		return errors.New("supply -host and at least one browser option")
	}
	host, err := filepath.Abs(host)
	if err != nil {
		return err
	}
	info, err := os.Stat(host)
	if err != nil {
		return err
	}
	if info.IsDir() {
		return errors.New("host path must be a file")
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return err
	}
	for _, entry := range []struct {
		browser, id string
		enabled     bool
	}{
		{"chrome", chromeID, chromeID != ""}, {"edge", edgeID, edgeID != ""}, {"firefox", "bridge@getdexo.net", firefox},
	} {
		if !entry.enabled {
			continue
		}
		manifest, err := newManifest(host, entry.browser, entry.id)
		if err != nil {
			return err
		}
		destination, err := manifestPath(home, entry.browser)
		if err != nil {
			return err
		}
		if err := os.MkdirAll(filepath.Dir(destination), 0700); err != nil {
			return err
		}
		data, err := json.MarshalIndent(manifest, "", "  ")
		if err != nil {
			return err
		}
		if err := os.WriteFile(destination, append(data, '\n'), 0600); err != nil {
			return err
		}
		if runtime.GOOS == "windows" {
			key := `HKCU\Software\` + map[string]string{"chrome": "Google\\Chrome", "edge": "Microsoft\\Edge", "firefox": "Mozilla"}[entry.browser] + `\NativeMessagingHosts\` + hostName
			cmd := exec.Command("reg", "add", key, "/ve", "/t", "REG_SZ", "/d", destination, "/f")
			if output, err := cmd.CombinedOutput(); err != nil {
				return fmt.Errorf("register %s: %s: %w", entry.browser, output, err)
			}
		}
		fmt.Println(entry.browser+":", destination)
	}
	return nil
}

func newManifest(host, browser, id string) (hostManifest, error) {
	m := hostManifest{Name: hostName, Description: "Dexo download manager browser bridge", Path: host, Type: "stdio"}
	switch browser {
	case "chrome", "edge":
		if len(id) != 32 {
			return m, errors.New("Chrome and Edge extension IDs must be 32 characters")
		}
		for _, c := range id {
			if c < 'a' || c > 'p' {
				return m, errors.New("invalid Chrome or Edge extension ID")
			}
		}
		m.AllowedOrigins = []string{"chrome-extension://" + id + "/"}
	case "firefox":
		m.AllowedExtensions = []string{id}
	default:
		return m, errors.New("unsupported browser")
	}
	return m, nil
}

func manifestPath(home, browser string) (string, error) {
	var dir string
	switch runtime.GOOS {
	case "darwin":
		dir = map[string]string{"chrome": "Library/Application Support/Google/Chrome/NativeMessagingHosts", "edge": "Library/Application Support/Microsoft Edge/NativeMessagingHosts", "firefox": "Library/Application Support/Mozilla/NativeMessagingHosts"}[browser]
	case "linux":
		dir = map[string]string{"chrome": ".config/google-chrome/NativeMessagingHosts", "edge": ".config/microsoft-edge/NativeMessagingHosts", "firefox": ".mozilla/native-messaging-hosts"}[browser]
	case "windows":
		dir = filepath.Join("AppData", "Local", "Dexo", "NativeMessagingHosts", browser)
	default:
		return "", errors.New("unsupported operating system")
	}
	return filepath.Join(home, dir, hostName+".json"), nil
}
