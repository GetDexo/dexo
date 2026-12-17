package main

import (
	"context"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"time"

	"github.com/GetDexo/dexo/internal/site"
)

// doctorEnv keeps the read-only checks testable on every build platform.
type doctorEnv struct {
	goos, home, executable string
	readFile               func(string) ([]byte, error)
	stat                   func(string) (os.FileInfo, error)
	lookPath               func(string) (string, error)
	version                func(context.Context, string) (string, error)
	denoVersion            func(context.Context, string) (string, error)
	service                func(context.Context, string) (bool, error)
	registry               func(context.Context, string) (string, bool, error)
}

func defaultDoctorEnv() doctorEnv {
	home, _ := os.UserHomeDir()
	executable, _ := os.Executable()
	return doctorEnv{
		goos: runtime.GOOS, home: home, executable: executable,
		readFile: os.ReadFile, stat: os.Stat, lookPath: site.FindTool,
		version: func(ctx context.Context, path string) (string, error) {
			ctx, cancel := context.WithTimeout(ctx, 3*time.Second)
			defer cancel()
			output, err := exec.CommandContext(ctx, path, "--version").Output()
			if len(output) > 128 {
				return "", errors.New("version output too long")
			}
			return strings.TrimSpace(string(output)), err
		},
		denoVersion: func(ctx context.Context, path string) (string, error) {
			ctx, cancel := context.WithTimeout(ctx, 3*time.Second)
			defer cancel()
			output, err := exec.CommandContext(ctx, path, "--version").Output()
			if err != nil || len(output) > 512 {
				return "", errors.New("Deno version check failed")
			}
			return parseDenoVersion(string(output))
		},
		service:  serviceReady,
		registry: queryDoctorRegistry,
	}
}

func runDoctor(ctx context.Context, dir string, out io.Writer, env doctorEnv) error {
	fmt.Fprintln(out, "Dexo doctor (read-only)")
	binDir := filepath.Dir(env.executable)
	if regularFile(env.stat, env.executable) {
		fmt.Fprintln(out, "CLI/service binary: OK")
	} else {
		fmt.Fprintln(out, "CLI/service binary: unavailable; install a Dexo release archive")
	}
	if regularFile(env.stat, filepath.Join(binDir, doctorProgram(env.goos, "dexo-desktop"))) {
		fmt.Fprintln(out, "Desktop binary: OK")
	} else {
		fmt.Fprintln(out, "Desktop binary: missing beside dxo; install the complete Dexo release archive")
	}
	if path, err := env.lookPath("yt-dlp"); err == nil {
		if v, err := env.version(ctx, path); err == nil && safeVersion(v) {
			fmt.Fprintln(out, "yt-dlp: OK ("+v+")")
		} else {
			fmt.Fprintln(out, "yt-dlp: found but version check failed; reinstall or update yt-dlp")
		}
	} else {
		fmt.Fprintln(out, "yt-dlp: missing (optional for site downloads); install it in a common location or add it to the Dexo service PATH")
	}
	fmt.Fprintln(out, "YouTube JavaScript: "+doctorDeno(ctx, env))
	for _, tool := range []string{"ffmpeg", "ffprobe"} {
		if _, err := env.lookPath(tool); err == nil {
			fmt.Fprintln(out, tool+": found (needed for audio extraction and some site formats)")
		} else {
			fmt.Fprintln(out, tool+": missing (needed for audio extraction and some site formats); install FFmpeg in a common location or add it to the Dexo service PATH")
		}
	}
	serviceStatus := "stopped; run dxo ui or dxo serve"
	if token, err := env.readFile(filepath.Join(dir, "token")); err == nil {
		trimmed := strings.TrimSpace(string(token))
		if len(trimmed) == 64 {
			if _, err := hex.DecodeString(trimmed); err == nil {
				if ready, err := env.service(ctx, trimmed); ready && err == nil {
					serviceStatus = "running"
				} else if err != nil {
					serviceStatus = "unavailable or authentication failed; check the local service and DEXO_HOME"
				}
			}
		}
	}
	fmt.Fprintln(out, "Local service: "+serviceStatus)
	fmt.Fprintln(out, "Browser native hosts:")
	for _, browser := range []string{"Chrome", "Edge", "Firefox"} {
		name := strings.ToLower(browser)
		status := doctorBrowser(ctx, env, name)
		fmt.Fprintf(out, "  %s: %s\n", browser, status)
	}
	if env.goos == "darwin" {
		fmt.Fprintln(out, "  Safari: use the separate Safari app integration; native-host manifests do not apply")
	}
	return nil
}

func doctorDeno(ctx context.Context, env doctorEnv) string {
	path, err := env.lookPath("deno")
	if err != nil {
		if node := doctorNode(ctx, env); node != "" {
			return "Deno missing; " + node
		}
		return "Deno missing (recommended for YouTube); install Deno 2.3+ and ensure yt-dlp-ejs scripts are available; other sites do not require it"
	}
	if env.denoVersion == nil {
		if node := doctorNode(ctx, env); node != "" {
			return "Deno version could not be checked; " + node
		}
		return "Deno found but version could not be checked; YouTube also needs yt-dlp-ejs scripts"
	}
	v, err := env.denoVersion(ctx, path)
	if err != nil || !safeVersion(v) {
		if node := doctorNode(ctx, env); node != "" {
			return "Deno version could not be checked; " + node
		}
		return "Deno found but version could not be checked; YouTube needs Deno 2.3+ or another configured supported runtime, plus yt-dlp-ejs scripts"
	}
	if !denoSupported(v) {
		if node := doctorNode(ctx, env); node != "" {
			return "Deno " + v + " is too old for YouTube; " + node
		}
		return "Deno " + v + " is too old for YouTube; install Deno 2.3+ or configure another supported runtime in yt-dlp"
	}
	return "Deno " + v + " found for YouTube; yt-dlp-ejs scripts are also required (not checked)"
}

func doctorNode(ctx context.Context, env doctorEnv) string {
	path, err := env.lookPath("node")
	if err != nil || env.version == nil {
		return ""
	}
	version, err := env.version(ctx, path)
	if err != nil || !site.SupportedNodeVersion(version) {
		return ""
	}
	return "Node " + version + " found and enabled as an alternative; yt-dlp-ejs scripts are also required (not checked)"
}

func parseDenoVersion(output string) (string, error) {
	first, _, _ := strings.Cut(output, "\n")
	fields := strings.Fields(first)
	if len(fields) < 2 || fields[0] != "deno" || !safeVersion(fields[1]) {
		return "", errors.New("invalid Deno version output")
	}
	if _, _, ok := denoVersionParts(fields[1]); !ok {
		return "", errors.New("invalid Deno version output")
	}
	return fields[1], nil
}

func denoSupported(version string) bool {
	major, minor, ok := denoVersionParts(version)
	return ok && (major > 2 || major == 2 && minor >= 3)
}

func denoVersionParts(version string) (int, int, bool) {
	parts := strings.Split(version, ".")
	if len(parts) != 3 {
		return 0, 0, false
	}
	major, errMajor := strconv.Atoi(parts[0])
	minor, errMinor := strconv.Atoi(parts[1])
	_, errPatch := strconv.Atoi(parts[2])
	if errMajor != nil || errMinor != nil || errPatch != nil || major < 0 || minor < 0 {
		return 0, 0, false
	}
	return major, minor, true
}

func doctorProgram(goos, base string) string {
	if goos == "windows" {
		return base + ".exe"
	}
	return base
}

func regularFile(stat func(string) (os.FileInfo, error), path string) bool {
	info, err := stat(path)
	return err == nil && info.Mode().IsRegular()
}

func safeVersion(v string) bool {
	if v == "" || len(v) > 64 {
		return false
	}
	if v[0] < '0' || v[0] > '9' {
		return false
	}
	for _, c := range v {
		if (c >= '0' && c <= '9') || (c >= 'A' && c <= 'Z') || (c >= 'a' && c <= 'z') || c == '.' || c == '_' || c == '-' || c == '+' {
			continue
		}
		return false
	}
	return true
}

type doctorManifest struct {
	Name              string   `json:"name"`
	Path              string   `json:"path"`
	Type              string   `json:"type"`
	AllowedOrigins    []string `json:"allowed_origins"`
	AllowedExtensions []string `json:"allowed_extensions"`
}

func doctorBrowser(ctx context.Context, env doctorEnv, browser string) string {
	path := doctorManifestPath(env.goos, env.home, browser)
	if path == "" {
		return "not checked on this operating system"
	}
	data, err := env.readFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return "not registered; see docs/INSTALL.md browser setup"
	}
	if err != nil {
		return "manifest unreadable; check file permissions"
	}
	if len(data) > 16*1024 {
		return "invalid manifest; rerun dexo-host-install"
	}
	var manifest doctorManifest
	if json.Unmarshal(data, &manifest) != nil || manifest.Name != "net.getdexo.bridge" || manifest.Type != "stdio" || !filepath.IsAbs(manifest.Path) {
		return "invalid manifest; rerun dexo-host-install"
	}
	if browser == "firefox" && len(manifest.AllowedExtensions) == 0 || browser != "firefox" && len(manifest.AllowedOrigins) == 0 {
		return "invalid manifest; rerun dexo-host-install"
	}
	if !regularFile(env.stat, manifest.Path) {
		return "registered host binary missing; rerun dexo-host-install"
	}
	if env.goos == "windows" {
		value, found, err := env.registry(ctx, doctorRegistryKey(browser))
		if err != nil {
			return "manifest OK; registry could not be checked"
		}
		if !found {
			return "manifest present but registry missing; rerun dexo-host-install"
		}
		if !strings.EqualFold(filepath.Clean(value), filepath.Clean(path)) {
			return "registry points elsewhere; inspect registration before reinstalling"
		}
	}
	return "registered"
}

func doctorManifestPath(goos, home, browser string) string {
	if home == "" {
		return ""
	}
	var dir string
	switch goos {
	case "darwin":
		dir = map[string]string{"chrome": "Library/Application Support/Google/Chrome/NativeMessagingHosts", "edge": "Library/Application Support/Microsoft Edge/NativeMessagingHosts", "firefox": "Library/Application Support/Mozilla/NativeMessagingHosts"}[browser]
	case "linux":
		dir = map[string]string{"chrome": ".config/google-chrome/NativeMessagingHosts", "edge": ".config/microsoft-edge/NativeMessagingHosts", "firefox": ".mozilla/native-messaging-hosts"}[browser]
	case "windows":
		if browser == "chrome" || browser == "edge" || browser == "firefox" {
			dir = "AppData/Local/Dexo/NativeMessagingHosts/" + browser
		}
	}
	if dir == "" {
		return ""
	}
	return filepath.Join(home, filepath.FromSlash(dir), "net.getdexo.bridge.json")
}

func doctorRegistryKey(browser string) string {
	base := map[string]string{"chrome": `Google\Chrome`, "edge": `Microsoft\Edge`, "firefox": `Mozilla`}[browser]
	return `HKCU\Software\` + base + `\NativeMessagingHosts\net.getdexo.bridge`
}

func queryDoctorRegistry(ctx context.Context, key string) (string, bool, error) {
	ctx, cancel := context.WithTimeout(ctx, 2*time.Second)
	defer cancel()
	output, err := exec.CommandContext(ctx, "reg", "query", key, "/ve").CombinedOutput()
	if err != nil {
		message := strings.ToLower(string(output))
		if strings.Contains(message, "unable to find") || strings.Contains(message, "does not exist") {
			return "", false, nil
		}
		return "", false, errors.New("registry query failed")
	}
	if len(output) > 16*1024 {
		return "", false, errors.New("registry output too long")
	}
	for _, line := range strings.Split(string(output), "\n") {
		if _, value, ok := strings.Cut(line, "REG_SZ"); ok {
			v := strings.TrimSpace(value)
			if v != "" {
				return v, true, nil
			}
		}
	}
	return "", false, errors.New("registry value unreadable")
}
