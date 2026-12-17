package site

import (
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
)

// FindTool finds an optional site tool even when a desktop launcher or login
// service has a smaller PATH than the user's terminal. PATH keeps precedence;
// fallback directories are limited to common user and package-manager bins.
func FindTool(name string) (string, error) {
	path, err := exec.LookPath(name)
	if err == nil {
		return path, nil
	}
	home, _ := os.UserHomeDir()
	return findToolInDirs(name, err, toolDirs(runtime.GOOS, home), exec.LookPath)
}

func toolDirs(goos, home string) []string {
	dirs := []string{}
	if home != "" {
		dirs = append(dirs, filepath.Join(home, ".local", "bin"))
	}
	switch goos {
	case "darwin":
		dirs = append(dirs, "/opt/homebrew/bin", "/usr/local/bin", "/opt/local/bin")
	case "linux":
		dirs = append(dirs, "/home/linuxbrew/.linuxbrew/bin", "/usr/local/bin")
	case "windows":
		if home != "" {
			dirs = append(dirs, filepath.Join(home, "scoop", "shims"))
		}
	}
	return dirs
}

func findToolInDirs(name string, firstErr error, dirs []string, lookPath func(string) (string, error)) (string, error) {
	for _, dir := range dirs {
		path, err := lookPath(filepath.Join(dir, name))
		if err == nil {
			return path, nil
		}
	}
	return "", firstErr
}

// toolEnv lets yt-dlp find FFmpeg, ffprobe, Deno, and Node when discovered
// outside PATH. It changes only the child process environment, not the service.
func toolEnv(ytDlpPath string) []string {
	dirs := []string{filepath.Dir(ytDlpPath)}
	for _, name := range []string{"ffmpeg", "ffprobe", "deno", "node"} {
		if path, err := FindTool(name); err == nil {
			dirs = append(dirs, filepath.Dir(path))
		}
	}
	seen := map[string]bool{}
	unique := make([]string, 0, len(dirs))
	for _, dir := range dirs {
		if dir != "" && !seen[dir] {
			seen[dir] = true
			unique = append(unique, dir)
		}
	}
	path := strings.Join(unique, string(os.PathListSeparator))
	if existing := os.Getenv("PATH"); existing != "" {
		path += string(os.PathListSeparator) + existing
	}
	env := make([]string, 0, len(os.Environ())+1)
	for _, item := range os.Environ() {
		if !strings.HasPrefix(strings.ToUpper(item), "PATH=") {
			env = append(env, item)
		}
	}
	return append(env, "PATH="+path)
}
