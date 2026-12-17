package manager

import (
	"context"
	"crypto/rand"
	"crypto/subtle"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	"github.com/GetDexo/dexo/internal/site"
)

func Token(dir string) (string, error) {
	if err := os.MkdirAll(dir, 0700); err != nil {
		return "", err
	}
	path := filepath.Join(dir, "token")
	for attempt := 0; attempt < 100; attempt++ {
		info, err := os.Lstat(path)
		if err == nil {
			if !info.Mode().IsRegular() {
				return "", errors.New("service token must be a regular file, not a symlink or device")
			}
			if runtime.GOOS != "windows" && info.Mode().Perm()&0077 != 0 {
				return "", errors.New("service token is readable by other users; run chmod 600 on the token file")
			}
			f, err := os.Open(path)
			if errors.Is(err, os.ErrNotExist) {
				continue
			}
			if err != nil {
				return "", err
			}
			openedInfo, statErr := f.Stat()
			if statErr != nil {
				f.Close()
				return "", statErr
			}
			if !os.SameFile(info, openedInfo) {
				f.Close()
				continue
			}
			data, readErr := io.ReadAll(io.LimitReader(f, 129))
			closeErr := f.Close()
			if readErr != nil {
				return "", readErr
			}
			if closeErr != nil {
				return "", closeErr
			}
			if len(data) > 128 {
				return "", errors.New("invalid service token")
			}
			value := strings.TrimSpace(string(data))
			if len(value) == 64 {
				if _, err := hex.DecodeString(value); err == nil {
					return value, nil
				}
			}
			if value != "" {
				return "", errors.New("invalid service token")
			}
			time.Sleep(10 * time.Millisecond)
			continue
		}
		if !errors.Is(err, os.ErrNotExist) {
			return "", err
		}
		var b [32]byte
		if _, err := rand.Read(b[:]); err != nil {
			return "", err
		}
		value := hex.EncodeToString(b[:])
		f, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
		if errors.Is(err, os.ErrExist) {
			continue
		}
		if err != nil {
			return "", err
		}
		if _, err := f.WriteString(value + "\n"); err != nil {
			f.Close()
			os.Remove(path)
			return "", err
		}
		if err := f.Close(); err != nil {
			return "", err
		}
		return value, nil
	}
	return "", fmt.Errorf("service token at %s is empty", path)
}

func Handler(m *Manager, token string, shutdown ...func()) http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("POST /v1/ui/credentials/basic", m.captureBasicCredential)
	mux.HandleFunc("POST /v1/shutdown", func(w http.ResponseWriter, r *http.Request) {
		if len(shutdown) == 0 || shutdown[0] == nil {
			http.Error(w, "shutdown is unavailable", http.StatusServiceUnavailable)
			return
		}
		m.BeginShutdown()
		shutdown[0]()
		writeJSON(w, http.StatusOK, map[string]string{"status": "stopped"})
	})
	mux.HandleFunc("GET /v1/settings", func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, http.StatusOK, m.GetSettings())
	})
	mux.HandleFunc("PUT /v1/settings", func(w http.ResponseWriter, r *http.Request) {
		var settings Settings
		decoder := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1024))
		decoder.DisallowUnknownFields()
		if err := decoder.Decode(&settings); err != nil {
			http.Error(w, "invalid settings JSON", http.StatusBadRequest)
			return
		}
		var extra any
		if err := decoder.Decode(&extra); err != io.EOF {
			http.Error(w, "invalid settings JSON", http.StatusBadRequest)
			return
		}
		if err := m.SetSettings(settings); err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
		writeJSON(w, http.StatusOK, settings)
	})
	mux.HandleFunc("GET /v1/jobs", func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, http.StatusOK, m.List(r.URL.Query().Get("all") == "true"))
	})
	mux.HandleFunc("GET /v1/site/formats", func(w http.ResponseWriter, r *http.Request) {
		ctx, cancel := context.WithTimeout(r.Context(), 25*time.Second)
		defer cancel()
		result, err := site.ListFormats(ctx, r.URL.Query().Get("url"), r.URL.Query().Get("cookies_from_browser"))
		if err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
		writeJSON(w, http.StatusOK, map[string]string{"text": result})
	})
	mux.HandleFunc("GET /v1/torrent/files", func(w http.ResponseWriter, r *http.Request) {
		source := r.URL.Query().Get("source")
		if len(source) == 0 || len(source) > 4096 {
			http.Error(w, "source must be a magnet link or local .torrent path", http.StatusBadRequest)
			return
		}
		ctx, cancel := context.WithTimeout(r.Context(), 25*time.Second)
		defer cancel()
		preview, err := m.PreviewTorrent(ctx, source)
		if err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
		writeJSON(w, http.StatusOK, preview)
	})
	mux.HandleFunc("POST /v1/jobs", func(w http.ResponseWriter, r *http.Request) {
		var input struct {
			Type           string   `json:"type"`
			Category       string   `json:"category"`
			URL            string   `json:"url"`
			Output         string   `json:"output"`
			Dir            string   `json:"dir"`
			Parts          int      `json:"parts"`
			SHA256         string   `json:"sha256"`
			BandwidthLimit int64    `json:"bandwidth_limit"`
			ProxyURL       string   `json:"proxy_url"`
			Mirrors        []string `json:"mirrors"`
			SecretRef      string   `json:"secret_ref"`
			Playlist       bool     `json:"playlist"`
			Format         string   `json:"format"`
			AudioFormat    string   `json:"audio_format"`
			SubtitleLang   string   `json:"subtitle_lang"`
			SubtitleFormat string   `json:"subtitle_format"`
			AutoSubtitles  bool     `json:"auto_subtitles"`
			MetadataOnly   bool     `json:"metadata_only"`
			CookieBrowser  string   `json:"cookies_from_browser"`
			SelectedFiles  []string `json:"selected_files"`
			InfoHash       string   `json:"info_hash"`
			MetadataID     string   `json:"metadata_id"`
			NotBefore      string   `json:"not_before"`
		}
		if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 64<<10)).Decode(&input); err != nil {
			http.Error(w, "invalid JSON", http.StatusBadRequest)
			return
		}
		if input.AudioFormat != "" && input.Type != "site" {
			http.Error(w, "audio_format is available for site jobs only", http.StatusBadRequest)
			return
		}
		if (input.SubtitleLang != "" || input.SubtitleFormat != "" || input.AutoSubtitles) && input.Type != "site" {
			http.Error(w, "subtitle options are available for site jobs only", http.StatusBadRequest)
			return
		}
		if input.MetadataOnly && input.Type != "site" {
			http.Error(w, "metadata_only is available for site jobs only", http.StatusBadRequest)
			return
		}
		if input.CookieBrowser != "" && input.Type != "site" {
			http.Error(w, "cookies_from_browser is available for site jobs only", http.StatusBadRequest)
			return
		}
		queued := false
		defer func() {
			if !queued && input.SecretRef != "" {
				m.cleanupPendingCredential(input.SecretRef)
			}
		}()
		if input.SecretRef != "" && input.Type != "" && input.Type != "file" && input.Type != "ftps" && input.Type != "ftpes" {
			http.Error(w, "credentials are available for HTTPS file and FTPS jobs only", http.StatusBadRequest)
			return
		}
		if err := ValidateCategory(input.Category); err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
		if len(input.Mirrors) > 0 && input.Type != "" && input.Type != "file" {
			http.Error(w, "mirrors are available for file jobs only", http.StatusBadRequest)
			return
		}
		if (input.SelectedFiles != nil || input.InfoHash != "" || input.MetadataID != "") && input.Type != "torrent" {
			http.Error(w, "selected_files, info_hash, and metadata_id are available for torrent jobs only", http.StatusBadRequest)
			return
		}
		notBefore, err := parseNotBefore(input.NotBefore, time.Now())
		if err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
		if input.Parts == 0 && (input.Type == "ftp" || input.Type == "ftps" || input.Type == "ftpes" || input.Type == "sftp") {
			input.Parts = 1
		} else if input.Parts == 0 {
			input.Parts = 4
		}
		var j Job
		switch input.Type {
		case "", "file":
			j, err = m.addFileWithAuthAt(input.URL, input.Output, input.Parts, input.SHA256, input.BandwidthLimit, input.ProxyURL, input.Category, notBefore, input.Mirrors, input.SecretRef)
		case "ftp", "ftps", "ftpes":
			if input.Parts != 1 || input.SHA256 != "" || input.Playlist || input.Dir != "" || input.Format != "" || input.AudioFormat != "" || input.BandwidthLimit != 0 || input.ProxyURL != "" {
				err = errors.New("FTP jobs require one part, an output file, and no file or site options")
			} else if !strings.HasPrefix(input.URL, input.Type+"://") {
				err = errors.New("FTP job type must match URL scheme")
			} else {
				j, err = m.addFTPWithAuthAt(input.URL, input.Output, input.Category, notBefore, input.SecretRef)
			}
		case "sftp":
			if input.Parts != 1 || input.SHA256 != "" || input.Playlist || input.Dir != "" || input.Format != "" || input.AudioFormat != "" || input.BandwidthLimit != 0 || input.ProxyURL != "" {
				err = errors.New("SFTP jobs require one part, an output file, and no file or site options")
			} else {
				j, err = m.addSFTPAt(input.URL, input.Output, input.Category, notBefore)
			}
		case "site":
			if input.BandwidthLimit != 0 || input.ProxyURL != "" {
				http.Error(w, "bandwidth limit and proxy are available for file and metalink jobs only", http.StatusBadRequest)
				return
			}
			if input.Dir == "" {
				input.Dir = input.Output
			}
			j, err = m.addSiteWithBrowserAt(input.URL, input.Dir, input.Playlist, input.Format, input.AudioFormat, input.SubtitleLang, input.SubtitleFormat, input.AutoSubtitles, input.MetadataOnly, input.CookieBrowser, input.Category, notBefore)
		case "metalink":
			if input.Dir == "" {
				input.Dir = input.Output
			}
			j, err = m.addMetalinkWithProxyAt(r.Context(), input.URL, input.Dir, input.Parts, input.BandwidthLimit, input.ProxyURL, input.Category, notBefore)
		case "torrent":
			if input.SHA256 != "" || input.Playlist || input.Format != "" || input.AudioFormat != "" || input.BandwidthLimit != 0 || input.ProxyURL != "" {
				err = errors.New("torrent jobs do not accept file or site options")
			} else {
				if input.Dir == "" {
					input.Dir = input.Output
				}
				j, err = m.addTorrentAt(input.URL, input.Dir, input.Category, notBefore, input.SelectedFiles, input.InfoHash, input.MetadataID)
			}
		default:
			http.Error(w, "type must be file, ftp, ftps, ftpes, sftp, site, metalink, or torrent", http.StatusBadRequest)
			return
		}
		if err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
		queued = true
		writeJSON(w, http.StatusCreated, j)
	})
	mux.HandleFunc("GET /v1/jobs/{id}", func(w http.ResponseWriter, r *http.Request) {
		j, err := m.Get(r.PathValue("id"))
		if err != nil {
			http.Error(w, "job not found", http.StatusNotFound)
			return
		}
		writeJSON(w, http.StatusOK, j)
	})
	mux.HandleFunc("DELETE /v1/jobs/{id}", func(w http.ResponseWriter, r *http.Request) {
		err := m.Delete(r.PathValue("id"))
		if errors.Is(err, ErrJobNotFound) {
			http.Error(w, "job not found", http.StatusNotFound)
			return
		}
		if errors.Is(err, ErrJobNotFinished) {
			http.Error(w, err.Error(), http.StatusConflict)
			return
		}
		if err != nil {
			http.Error(w, "could not save job history", http.StatusInternalServerError)
			return
		}
		w.WriteHeader(http.StatusNoContent)
	})
	mux.HandleFunc("POST /v1/jobs/{id}/recover", func(w http.ResponseWriter, r *http.Request) {
		var input struct {
			LegacyRoot     string `json:"legacy_root"`
			DestinationDir string `json:"destination_dir"`
		}
		decoder := json.NewDecoder(http.MaxBytesReader(w, r.Body, 8192))
		decoder.DisallowUnknownFields()
		if err := decoder.Decode(&input); err != nil || input.LegacyRoot == "" || input.DestinationDir == "" {
			http.Error(w, "legacy_root and destination_dir are required", http.StatusBadRequest)
			return
		}
		var extra any
		if err := decoder.Decode(&extra); err != io.EOF {
			http.Error(w, "invalid recovery JSON", http.StatusBadRequest)
			return
		}
		j, err := m.RecoverLegacyTorrent(r.Context(), r.PathValue("id"), input.LegacyRoot, input.DestinationDir)
		if errors.Is(err, os.ErrNotExist) {
			http.Error(w, "job not found", http.StatusNotFound)
			return
		}
		if err != nil {
			http.Error(w, err.Error(), http.StatusConflict)
			return
		}
		writeJSON(w, http.StatusOK, j)
	})
	mux.HandleFunc("POST /v1/jobs/{id}/{action}", func(w http.ResponseWriter, r *http.Request) {
		j, err := m.Action(r.PathValue("id"), r.PathValue("action"))
		if errors.Is(err, os.ErrNotExist) {
			http.Error(w, "job not found", http.StatusNotFound)
			return
		}
		if err != nil {
			http.Error(w, err.Error(), http.StatusConflict)
			return
		}
		writeJSON(w, http.StatusOK, j)
	})
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if subtle.ConstantTimeCompare([]byte(r.Header.Get("Authorization")), []byte("Bearer "+token)) != 1 {
			http.Error(w, "unauthorized", http.StatusUnauthorized)
			return
		}
		mux.ServeHTTP(w, r)
	})
}

func writeJSON(w http.ResponseWriter, status int, value any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(value)
}
