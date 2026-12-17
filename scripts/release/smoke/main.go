// Command smoke extracts the current platform's portable archive, installs it
// into an isolated temporary home, checks status and CLI across an upgrade,
// and uninstalls it.
package main

import (
	"archive/tar"
	"archive/zip"
	"bytes"
	"compress/gzip"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/GetDexo/dexo/internal/desktop"
)

func main() {
	version := flag.String("version", "", "release version")
	dir := flag.String("dir", "dist", "directory containing the current platform archive")
	windowsAutostart := flag.Bool("windows-autostart", false, "exercise the real Windows HKCU Run entry (CI only)")
	flag.Parse()
	if *version == "" || flag.NArg() != 0 {
		fail(errors.New("usage: go run ./scripts/release/smoke -version VERSION -dir ARCHIVE_DIR"))
	}
	if *windowsAutostart && (runtime.GOOS != "windows" || os.Getenv("GITHUB_ACTIONS") != "true") {
		fail(errors.New("-windows-autostart requires Windows GitHub Actions runner"))
	}
	if err := smoke(*version, *dir, *windowsAutostart); err != nil {
		fail(err)
	}
}

func fail(err error) {
	fmt.Fprintln(os.Stderr, "install smoke:", err)
	os.Exit(1)
}

func smoke(version, dir string, windowsAutostart bool) error {
	root := fmt.Sprintf("dexo-%s-%s-%s", version, runtime.GOOS, runtime.GOARCH)
	extension := ".tar.gz"
	programExtension := ""
	if runtime.GOOS == "windows" {
		extension, programExtension = ".zip", ".exe"
	}
	archive := filepath.Join(dir, root+extension)
	temp, err := os.MkdirTemp("", "dexo-install-smoke-*")
	if err != nil {
		return err
	}
	defer os.RemoveAll(temp)
	if runtime.GOOS == "windows" {
		err = extractZip(archive, temp)
	} else {
		err = extractTarGz(archive, temp)
	}
	if err != nil {
		return err
	}
	installer := filepath.Join(temp, root, "dexo-install"+programExtension)
	target := filepath.Join(temp, "installed")
	home := filepath.Join(temp, "home")
	if err := os.MkdirAll(home, 0700); err != nil {
		return err
	}
	env := isolatedHomeEnv(home)
	autostart := runtime.GOOS != "windows" || windowsAutostart
	if err := checkStatus(installer, env, target, "not_installed", "absent", expectedAutostartState(false, windowsAutostart)); err != nil {
		return fmt.Errorf("before install: %w", err)
	}
	installArgs := []string{"install", "-to", target, "-desktop"}
	if autostart {
		installArgs = append(installArgs, "-autostart")
	}
	if err := command(env, installer, installArgs...); err != nil {
		return err
	}
	if err := checkStatus(installer, env, target, "ok", "ok", expectedAutostartState(autostart, windowsAutostart)); err != nil {
		return fmt.Errorf("after install: %w", err)
	}
	// A second install is an upgrade and must retain receipt-owned launchers.
	if err := command(env, installer, "install", "-to", target); err != nil {
		return err
	}
	if err := checkStatus(installer, env, target, "ok", "ok", expectedAutostartState(autostart, windowsAutostart)); err != nil {
		return fmt.Errorf("after upgrade: %w", err)
	}
	cli := filepath.Join(target, "dxo"+programExtension)
	output, err := run(env, cli, "version")
	if err != nil {
		return fmt.Errorf("installed CLI version: %s: %w", strings.TrimSpace(string(output)), err)
	}
	if strings.TrimSpace(string(output)) != "dxo "+version {
		return fmt.Errorf("installed CLI version: %q, want %q", strings.TrimSpace(string(output)), "dxo "+version)
	}
	launcher := filepath.Join(target, "dexo-desktop"+programExtension)
	launcherCLI, launcherArgs, err := desktop.CLICommand(launcher, runtime.GOOS)
	if err != nil || launcherCLI != cli || strings.Join(launcherArgs, " ") != "ui -window" {
		return fmt.Errorf("installed desktop launcher cannot dispatch adjacent CLI: path=%q args=%v err=%v", launcherCLI, launcherArgs, err)
	}
	if err := smokeInstalledQueue(env, cli, home); err != nil {
		return fmt.Errorf("installed queue and UI: %w", err)
	}
	if err := command(env, installer, "uninstall", "-to", target); err != nil {
		return err
	}
	if err := checkStatus(installer, env, target, "not_installed", "absent", expectedAutostartState(false, windowsAutostart)); err != nil {
		return fmt.Errorf("after uninstall: %w", err)
	}
	if _, err := os.Stat(target); !errors.Is(err, os.ErrNotExist) {
		return fmt.Errorf("installation remains after uninstall: %v", err)
	}
	fmt.Printf("verified install, upgrade, CLI/UI pause and resume across restart, shutdown, status, and uninstall for %s/%s\n", runtime.GOOS, runtime.GOARCH)
	return nil
}

func smokeInstalledQueue(env []string, cli, home string) error {
	// Never attach to, stop, or inspect a service outside this isolated home.
	listener, err := net.Listen("tcp", "127.0.0.1:39009")
	if err != nil {
		return fmt.Errorf("local Dexo port is already in use: %w", err)
	}
	listener.Close()

	payload := bytes.Repeat([]byte("dexo installed queue smoke\n"), 4096)
	fixture := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("ETag", `"dexo-smoke-v1"`)
		http.ServeContent(w, r, "fixture.bin", time.Time{}, bytes.NewReader(payload))
	}))
	defer fixture.Close()
	destination := filepath.Join(home, "downloaded.bin")
	stopped := false
	defer func() {
		if !stopped {
			_, _ = run(env, cli, "shutdown")
		}
	}()

	output, err := run(env, cli, "add", "-json", "-o", destination, "-parts", "2", fixture.URL)
	if err != nil {
		return fmt.Errorf("add local fixture: %s: %w", strings.TrimSpace(string(output)), err)
	}
	var job struct {
		ID    string `json:"id"`
		State string `json:"state"`
		Error string `json:"error"`
	}
	if err := json.Unmarshal(output, &job); err != nil || job.ID == "" {
		return fmt.Errorf("invalid add response %q: %v", output, err)
	}
	deadline := time.Now().Add(20 * time.Second)
	for {
		output, err = run(env, cli, "inspect", job.ID)
		if err != nil {
			return fmt.Errorf("inspect job: %s: %w", strings.TrimSpace(string(output)), err)
		}
		if err := json.Unmarshal(output, &job); err != nil {
			return fmt.Errorf("invalid inspect response: %w", err)
		}
		if job.State == "completed" {
			break
		}
		if job.State == "failed" || job.State == "canceled" || time.Now().After(deadline) {
			return fmt.Errorf("local fixture job ended in %s: %s", job.State, job.Error)
		}
		time.Sleep(100 * time.Millisecond)
	}
	data, err := os.ReadFile(destination)
	if err != nil || !bytes.Equal(data, payload) {
		return fmt.Errorf("installed CLI wrote incorrect fixture bytes: %v", err)
	}
	output, err = run(env, cli, "ps", "-a", "-json")
	if err != nil || !bytes.Contains(output, []byte(job.ID)) {
		return fmt.Errorf("completed job missing from CLI queue: %s: %w", strings.TrimSpace(string(output)), err)
	}
	// The same installed CLI should accept a URL without -o. The service owns
	// destination selection, so this also exercises the UI/API default path.
	output, err = run(env, cli, "add", "-json", fixture.URL+"/file%3Aname.bin")
	if err != nil {
		return fmt.Errorf("add fixture without output: %s: %w", strings.TrimSpace(string(output)), err)
	}
	var automatic struct {
		ID     string `json:"id"`
		State  string `json:"state"`
		Error  string `json:"error"`
		Output string `json:"output"`
	}
	if err := json.Unmarshal(output, &automatic); err != nil || automatic.ID == "" {
		return fmt.Errorf("invalid automatic-output add response %q: %v", output, err)
	}
	if filepath.Dir(automatic.Output) != filepath.Join(home, "Downloads") || !strings.HasPrefix(filepath.Base(automatic.Output), "file_name-dexo-") {
		return fmt.Errorf("unsafe automatic output path: %q", automatic.Output)
	}
	deadline = time.Now().Add(20 * time.Second)
	for automatic.State != "completed" {
		if automatic.State == "failed" || automatic.State == "canceled" || time.Now().After(deadline) {
			return fmt.Errorf("automatic-output fixture ended in %s: %s", automatic.State, automatic.Error)
		}
		time.Sleep(100 * time.Millisecond)
		output, err = run(env, cli, "inspect", automatic.ID)
		if err != nil {
			return fmt.Errorf("inspect automatic-output fixture: %s: %w", strings.TrimSpace(string(output)), err)
		}
		if err := json.Unmarshal(output, &automatic); err != nil {
			return fmt.Errorf("decode automatic-output fixture: %w", err)
		}
	}
	data, err = os.ReadFile(automatic.Output)
	if err != nil || !bytes.Equal(data, payload) {
		return fmt.Errorf("automatic-output fixture bytes differ: %v", err)
	}

	client := &http.Client{Timeout: 3 * time.Second}
	baseURL := "http://127.0.0.1:39009"
	ui, err := client.Get(baseURL + "/ui/")
	if err != nil {
		return fmt.Errorf("load installed UI: %w", err)
	}
	uiBody, readErr := io.ReadAll(io.LimitReader(ui.Body, 128*1024))
	ui.Body.Close()
	if readErr != nil || ui.StatusCode != http.StatusOK || !bytes.Contains(uiBody, []byte("/ui/app.js")) || ui.Header.Get("Content-Security-Policy") == "" {
		return fmt.Errorf("installed UI shell unavailable: status=%d read=%v", ui.StatusCode, readErr)
	}
	app, err := client.Get(baseURL + "/ui/app.js")
	if err != nil {
		return fmt.Errorf("load installed UI application: %w", err)
	}
	appBody, readErr := io.ReadAll(io.LimitReader(app.Body, 256*1024))
	app.Body.Close()
	if readErr != nil || app.StatusCode != http.StatusOK || !bytes.Contains(appBody, []byte("/v1/jobs")) {
		return fmt.Errorf("installed UI application unavailable: status=%d read=%v", app.StatusCode, readErr)
	}
	unauthorized, err := client.Get(baseURL + "/v1/jobs?all=true")
	if err != nil {
		return fmt.Errorf("check installed queue authentication: %w", err)
	}
	unauthorized.Body.Close()
	if unauthorized.StatusCode != http.StatusUnauthorized {
		return fmt.Errorf("installed queue API returned %d without a token", unauthorized.StatusCode)
	}
	token, err := os.ReadFile(filepath.Join(home, ".dexo", "token"))
	if err != nil {
		return fmt.Errorf("read isolated service token: %w", err)
	}
	request, err := http.NewRequest(http.MethodGet, baseURL+"/v1/jobs?all=true", nil)
	if err != nil {
		return err
	}
	request.Header.Set("Authorization", "Bearer "+strings.TrimSpace(string(token)))
	response, err := client.Do(request)
	if err != nil {
		return fmt.Errorf("load UI queue API: %w", err)
	}
	apiBody, readErr := io.ReadAll(io.LimitReader(response.Body, 128*1024))
	response.Body.Close()
	if readErr != nil || response.StatusCode != http.StatusOK || !bytes.Contains(apiBody, []byte(job.ID)) {
		return fmt.Errorf("installed UI API cannot see CLI job: status=%d read=%v", response.StatusCode, readErr)
	}
	if err := smokeCrossControl(env, cli, home, client, baseURL, strings.TrimSpace(string(token))); err != nil {
		return err
	}
	if err := command(env, cli, "shutdown"); err != nil {
		return err
	}
	stopped = true
	return awaitFreeLocalPort(5 * time.Second)
}

// Exercise the UI's authenticated job action, persistence over a service
// restart, and the CLI's resume action on the same installed job. The first
// transfer deliberately stalls after sending bytes, so pause cannot race a
// small fixture's completion.
func smokeCrossControl(env []string, cli, home string, client *http.Client, baseURL, token string) error {
	payload := bytes.Repeat([]byte("dexo CLI and UI share one queue\n"), 4096)
	started := make(chan struct{})
	var startOnce sync.Once
	var finish atomic.Bool
	fixture := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("ETag", `"cross-control-v1"`)
		if r.Header.Get("Range") != "" {
			http.ServeContent(w, r, "cross-control.bin", time.Time{}, bytes.NewReader(payload))
			return
		}
		if finish.Load() {
			http.ServeContent(w, r, "cross-control.bin", time.Time{}, bytes.NewReader(payload))
			return
		}
		w.Header().Set("Content-Length", fmt.Sprint(len(payload)))
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write(payload[:1024])
		if flusher, ok := w.(http.Flusher); ok {
			flusher.Flush()
		}
		startOnce.Do(func() { close(started) })
		<-r.Context().Done()
	}))
	defer fixture.Close()
	destination := filepath.Join(home, "cross-control.bin")
	output, err := run(env, cli, "add", "-json", "-o", destination, "-parts", "1", fixture.URL)
	if err != nil {
		return fmt.Errorf("add cross-control fixture: %s: %w", strings.TrimSpace(string(output)), err)
	}
	var job struct {
		ID    string `json:"id"`
		State string `json:"state"`
		Error string `json:"error"`
	}
	if err := json.Unmarshal(output, &job); err != nil || job.ID == "" {
		return fmt.Errorf("invalid cross-control add response %q: %v", output, err)
	}
	select {
	case <-started:
	case <-time.After(5 * time.Second):
		return errors.New("cross-control HTTP transfer did not start")
	}
	if err := expectUIJob(client, baseURL, token, job.ID, "running"); err != nil {
		return fmt.Errorf("UI did not see CLI running job: %w", err)
	}
	request, err := http.NewRequest(http.MethodPost, baseURL+"/v1/jobs/"+job.ID+"/pause", nil)
	if err != nil {
		return err
	}
	request.Header.Set("Authorization", "Bearer "+token)
	response, err := client.Do(request)
	if err != nil {
		return fmt.Errorf("pause through UI API: %w", err)
	}
	pausedBody, readErr := io.ReadAll(io.LimitReader(response.Body, 16*1024))
	response.Body.Close()
	if readErr != nil || response.StatusCode != http.StatusOK || json.Unmarshal(pausedBody, &job) != nil || job.State != "paused" {
		return fmt.Errorf("UI pause failed: status=%d body=%s read=%v", response.StatusCode, pausedBody, readErr)
	}
	if err := command(env, cli, "shutdown"); err != nil {
		return fmt.Errorf("shutdown paused service: %w", err)
	}
	if err := awaitFreeLocalPort(5 * time.Second); err != nil {
		return err
	}
	output, err = run(env, cli, "inspect", job.ID) // starts the service again
	if err != nil || json.Unmarshal(output, &job) != nil || job.State != "paused" {
		return fmt.Errorf("paused job after restart: %s: %w", output, err)
	}
	finish.Store(true)
	if err := command(env, cli, "resume", job.ID); err != nil {
		return fmt.Errorf("CLI resume after UI pause: %w", err)
	}
	deadline := time.Now().Add(20 * time.Second)
	for {
		output, err = run(env, cli, "inspect", job.ID)
		if err != nil || json.Unmarshal(output, &job) != nil {
			return fmt.Errorf("inspect resumed job: %s: %w", output, err)
		}
		if job.State == "completed" {
			break
		}
		if job.State == "failed" || job.State == "canceled" || time.Now().After(deadline) {
			return fmt.Errorf("resumed job ended in %s: %s", job.State, job.Error)
		}
		time.Sleep(100 * time.Millisecond)
	}
	data, err := os.ReadFile(destination)
	if err != nil || !bytes.Equal(data, payload) {
		return fmt.Errorf("cross-control transfer wrote incorrect bytes: %v", err)
	}
	return expectUIJob(client, baseURL, token, job.ID, "completed")
}

func expectUIJob(client *http.Client, baseURL, token, id, state string) error {
	request, err := http.NewRequest(http.MethodGet, baseURL+"/v1/jobs?all=true", nil)
	if err != nil {
		return err
	}
	request.Header.Set("Authorization", "Bearer "+token)
	response, err := client.Do(request)
	if err != nil {
		return err
	}
	defer response.Body.Close()
	if response.StatusCode != http.StatusOK {
		return fmt.Errorf("queue status %d", response.StatusCode)
	}
	var jobs []struct {
		ID    string `json:"id"`
		State string `json:"state"`
	}
	if err := json.NewDecoder(io.LimitReader(response.Body, 128*1024)).Decode(&jobs); err != nil {
		return err
	}
	for _, job := range jobs {
		if job.ID == id {
			if job.State != state {
				return fmt.Errorf("job %s state %s, want %s", id, job.State, state)
			}
			return nil
		}
	}
	return fmt.Errorf("job %s absent from UI queue", id)
}

func awaitFreeLocalPort(timeout time.Duration) error {
	deadline := time.Now().Add(timeout)
	for {
		listener, err := net.Listen("tcp", "127.0.0.1:39009")
		if err == nil {
			listener.Close()
			return nil
		}
		if time.Now().After(deadline) {
			return fmt.Errorf("installed service still owns port after shutdown: %w", err)
		}
		time.Sleep(50 * time.Millisecond)
	}
}

func expectedAutostartState(enabled, windowsAutostart bool) string {
	if runtime.GOOS == "windows" && !windowsAutostart {
		return "" // A local run must not inspect or change the user's HKCU Run entry.
	}
	if enabled {
		return "ok"
	}
	return "absent"
}

func isolatedHomeEnv(home string) []string {
	set := map[string]string{
		"HOME": home, "USERPROFILE": home,
		"LOCALAPPDATA":    filepath.Join(home, "AppData", "Local"),
		"APPDATA":         filepath.Join(home, "AppData", "Roaming"),
		"XDG_CONFIG_HOME": filepath.Join(home, ".config"),
		"XDG_DATA_HOME":   filepath.Join(home, ".local", "share"),
		"XDG_CACHE_HOME":  filepath.Join(home, ".cache"),
		"DEXO_HOME":       filepath.Join(home, ".dexo"),
	}
	env := make([]string, 0, len(os.Environ())+len(set))
	for _, item := range os.Environ() {
		name, _, ok := strings.Cut(item, "=")
		if _, replaced := set[strings.ToUpper(name)]; !ok || !replaced {
			env = append(env, item)
		}
	}
	for name, value := range set {
		env = append(env, name+"="+value)
	}
	return env
}

func run(env []string, program string, args ...string) ([]byte, error) {
	cmd := exec.Command(program, args...)
	cmd.Env = env
	return cmd.CombinedOutput()
}

func command(env []string, program string, args ...string) error {
	output, err := run(env, program, args...)
	if err != nil {
		return fmt.Errorf("%s %s: %s: %w", filepath.Base(program), strings.Join(args, " "), strings.TrimSpace(string(output)), err)
	}
	return nil
}

type smokeStatus struct {
	Target string `json:"target"`
	Files  struct {
		State string `json:"state"`
	} `json:"files"`
	Desktop struct {
		State string `json:"state"`
	} `json:"desktop"`
	Autostart struct {
		State string `json:"state"`
	} `json:"autostart"`
}

func checkStatus(installer string, env []string, target, files, desktop, autostart string) error {
	output, err := run(env, installer, "status", "-to", target, "-json")
	if err != nil {
		return fmt.Errorf("status -json: %s: %w", strings.TrimSpace(string(output)), err)
	}
	var status smokeStatus
	if err := json.Unmarshal(output, &status); err != nil {
		return fmt.Errorf("invalid status JSON: %w", err)
	}
	if status.Target != target || status.Files.State != files || status.Desktop.State != desktop || (autostart != "" && status.Autostart.State != autostart) {
		return fmt.Errorf("unexpected status: target=%q files=%q desktop=%q autostart=%q; want %q %q %q %q", status.Target, status.Files.State, status.Desktop.State, status.Autostart.State, target, files, desktop, autostart)
	}
	return nil
}

func writeEntry(root, name string, mode os.FileMode, source io.Reader) error {
	clean := filepath.Clean(filepath.FromSlash(name))
	if clean == "." || filepath.IsAbs(clean) || clean == ".." || strings.HasPrefix(clean, ".."+string(filepath.Separator)) {
		return fmt.Errorf("unsafe archive path %q", name)
	}
	path := filepath.Join(root, clean)
	if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		return err
	}
	file, err := os.OpenFile(path, os.O_CREATE|os.O_EXCL|os.O_WRONLY, mode.Perm())
	if err != nil {
		return err
	}
	if _, err := io.Copy(file, source); err != nil {
		file.Close()
		return err
	}
	return file.Close()
}

func extractTarGz(archive, target string) error {
	file, err := os.Open(archive)
	if err != nil {
		return err
	}
	defer file.Close()
	compressed, err := gzip.NewReader(file)
	if err != nil {
		return err
	}
	defer compressed.Close()
	reader := tar.NewReader(compressed)
	for {
		header, err := reader.Next()
		if errors.Is(err, io.EOF) {
			return nil
		}
		if err != nil {
			return err
		}
		if header.Typeflag != tar.TypeReg {
			return fmt.Errorf("unexpected archive entry %q", header.Name)
		}
		if err := writeEntry(target, header.Name, os.FileMode(header.Mode), reader); err != nil {
			return err
		}
	}
}

func extractZip(archive, target string) error {
	reader, err := zip.OpenReader(archive)
	if err != nil {
		return err
	}
	defer reader.Close()
	for _, entry := range reader.File {
		if !entry.Mode().IsRegular() {
			return fmt.Errorf("unexpected archive entry %q", entry.Name)
		}
		content, err := entry.Open()
		if err != nil {
			return err
		}
		err = writeEntry(target, entry.Name, entry.Mode(), content)
		content.Close()
		if err != nil {
			return err
		}
	}
	return nil
}
