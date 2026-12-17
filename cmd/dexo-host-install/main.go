// dexo-host-install registers or removes the Dexo native messaging host for the current user.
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
	"strings"
)

const hostName = "net.getdexo.bridge"
const hostDescription = "Dexo download manager browser bridge"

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
	chromeSelected := flag.Bool("chrome", false, "select Chrome for uninstall")
	edgeSelected := flag.Bool("edge", false, "select Edge for uninstall")
	firefox := flag.Bool("firefox", false, "select Firefox")
	remove := flag.Bool("uninstall", false, "remove selected Dexo browser registrations")
	flag.Parse()
	var err error
	if *remove {
		if *host != "" {
			err = errors.New("-host is not used with -uninstall")
		} else {
			err = uninstall(*chromeSelected || *chrome != "", *edgeSelected || *edge != "", *firefox)
		}
	} else if *chromeSelected || *edgeSelected {
		err = errors.New("use -chrome and -edge only with -uninstall; installation requires extension IDs")
	} else {
		err = install(*host, *chrome, *edge, *firefox)
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, "dexo host install:", err)
		os.Exit(1)
	}
}

func install(host, chromeID, edgeID string, firefox bool) error {
	home, err := os.UserHomeDir()
	if err != nil {
		return err
	}
	return installInto(host, chromeID, edgeID, firefox, home, runtime.GOOS, commandRegistry{})
}

type registrationPlan struct {
	browser, destination string
	data                 []byte
}

func installInto(host, chromeID, edgeID string, firefox bool, home, goos string, registry registryOps) error {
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
	var plans []registrationPlan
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
		destination, err := manifestPathForOS(home, entry.browser, goos)
		if err != nil {
			return err
		}
		if existing, err := os.ReadFile(destination); err == nil {
			if !ownedManifest(existing, entry.browser) {
				return fmt.Errorf("refusing to replace non-Dexo manifest at %s", destination)
			}
		} else if !errors.Is(err, os.ErrNotExist) {
			return err
		}
		if goos == "windows" {
			if err := checkRegistrationOwnership(registry, entry.browser, destination); err != nil {
				return err
			}
		}
		data, err := json.MarshalIndent(manifest, "", "  ")
		if err != nil {
			return err
		}
		plans = append(plans, registrationPlan{browser: entry.browser, destination: destination, data: append(data, '\n')})
	}
	for _, plan := range plans {
		if err := os.MkdirAll(filepath.Dir(plan.destination), 0700); err != nil {
			return err
		}
		if err := os.WriteFile(plan.destination, plan.data, 0600); err != nil {
			return err
		}
		if goos == "windows" {
			key := registryKey(plan.browser)
			cmd := exec.Command("reg", "add", key, "/ve", "/t", "REG_SZ", "/d", plan.destination, "/f")
			if output, err := cmd.CombinedOutput(); err != nil {
				return fmt.Errorf("register %s: %s: %w", plan.browser, output, err)
			}
		}
		fmt.Println(plan.browser+":", plan.destination)
	}
	return nil
}

func newManifest(host, browser, id string) (hostManifest, error) {
	m := hostManifest{Name: hostName, Description: hostDescription, Path: host, Type: "stdio"}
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

func manifestPathForOS(home, browser, goos string) (string, error) {
	dir, err := manifestRelativeDir(goos, browser)
	if err != nil {
		return "", err
	}
	return filepath.Join(home, filepath.FromSlash(dir), hostName+".json"), nil
}

func manifestRelativeDir(goos, browser string) (string, error) {
	if browser != "chrome" && browser != "edge" && browser != "firefox" {
		return "", errors.New("unsupported browser")
	}
	var dir string
	switch goos {
	case "darwin":
		dir = map[string]string{"chrome": "Library/Application Support/Google/Chrome/NativeMessagingHosts", "edge": "Library/Application Support/Microsoft Edge/NativeMessagingHosts", "firefox": "Library/Application Support/Mozilla/NativeMessagingHosts"}[browser]
	case "linux":
		dir = map[string]string{"chrome": ".config/google-chrome/NativeMessagingHosts", "edge": ".config/microsoft-edge/NativeMessagingHosts", "firefox": ".mozilla/native-messaging-hosts"}[browser]
	case "windows":
		dir = "AppData/Local/Dexo/NativeMessagingHosts/" + browser
	default:
		return "", errors.New("unsupported operating system")
	}
	return dir, nil
}

func registryKey(browser string) string {
	return `HKCU\Software\` + map[string]string{"chrome": `Google\Chrome`, "edge": `Microsoft\Edge`, "firefox": `Mozilla`}[browser] + `\NativeMessagingHosts\` + hostName
}

type registryOps interface {
	QueryDefault(key string) (string, bool, error)
	DeleteDefault(key string) error
}

func checkRegistrationOwnership(registry registryOps, browser, destination string) error {
	key := registryKey(browser)
	value, found, err := registry.QueryDefault(key)
	if err != nil {
		return err
	}
	if found && !strings.EqualFold(filepath.Clean(value), filepath.Clean(destination)) {
		return fmt.Errorf("refusing to replace registry value at %s: it points to %s", key, value)
	}
	return nil
}

type commandRegistry struct{}

func (commandRegistry) QueryDefault(key string) (string, bool, error) {
	output, err := exec.Command("reg", "query", key, "/ve").CombinedOutput()
	if err != nil {
		message := strings.ToLower(string(output))
		if strings.Contains(message, "unable to find") || strings.Contains(message, "does not exist") {
			return "", false, nil
		}
		return "", false, fmt.Errorf("query registry %s: %s: %w", key, output, err)
	}
	for _, line := range strings.Split(string(output), "\n") {
		if _, data, ok := strings.Cut(line, "REG_SZ"); ok {
			value := strings.TrimSpace(data)
			if value != "" {
				return value, true, nil
			}
		}
	}
	return "", false, fmt.Errorf("registry %s has no readable default REG_SZ value", key)
}

func (commandRegistry) DeleteDefault(key string) error {
	output, err := exec.Command("reg", "delete", key, "/ve", "/f").CombinedOutput()
	if err != nil {
		return fmt.Errorf("delete registry %s: %s: %w", key, output, err)
	}
	return nil
}

func uninstall(chrome, edge, firefox bool) error {
	if !chrome && !edge && !firefox {
		return errors.New("select at least one browser with -chrome, -edge, or -firefox")
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return err
	}
	return uninstallFrom(home, runtime.GOOS, chrome, edge, firefox, commandRegistry{})
}

func uninstallFrom(home, goos string, chrome, edge, firefox bool, registry registryOps) error {
	for _, entry := range []struct {
		name     string
		selected bool
	}{{"chrome", chrome}, {"edge", edge}, {"firefox", firefox}} {
		if !entry.selected {
			continue
		}
		path, err := manifestPathForOS(home, entry.name, goos)
		if err != nil {
			return err
		}
		data, err := os.ReadFile(path)
		present := err == nil
		if err != nil && !errors.Is(err, os.ErrNotExist) {
			return err
		}
		if present && !ownedManifest(data, entry.name) {
			return fmt.Errorf("refusing to remove non-Dexo manifest at %s", path)
		}
		if goos == "windows" {
			key := registryKey(entry.name)
			value, found, err := registry.QueryDefault(key)
			if err != nil {
				return err
			}
			if found {
				if !strings.EqualFold(filepath.Clean(value), filepath.Clean(path)) {
					return fmt.Errorf("refusing to remove registry value at %s: it points to %s", key, value)
				}
				if err := registry.DeleteDefault(key); err != nil {
					return err
				}
			}
		}
		if present {
			if err := os.Remove(path); err != nil && !errors.Is(err, os.ErrNotExist) {
				return err
			}
		}
		fmt.Println(entry.name + ": removed Dexo registration (if present)")
	}
	return nil
}

func ownedManifest(data []byte, browser string) bool {
	var manifest hostManifest
	if err := json.Unmarshal(data, &manifest); err != nil {
		return false
	}
	if manifest.Name != hostName || manifest.Description != hostDescription || manifest.Type != "stdio" || manifest.Path == "" {
		return false
	}
	switch browser {
	case "chrome", "edge":
		if len(manifest.AllowedOrigins) != 1 || len(manifest.AllowedExtensions) != 0 {
			return false
		}
		id := strings.TrimPrefix(manifest.AllowedOrigins[0], "chrome-extension://")
		id = strings.TrimSuffix(id, "/")
		expected, err := newManifest(manifest.Path, browser, id)
		return err == nil && manifest.AllowedOrigins[0] == expected.AllowedOrigins[0]
	case "firefox":
		return len(manifest.AllowedExtensions) == 1 && manifest.AllowedExtensions[0] == "bridge@getdexo.net" && len(manifest.AllowedOrigins) == 0
	default:
		return false
	}
}
