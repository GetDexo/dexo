// Package bridge implements Dexo's browser native messaging host.
// It accepts explicit URL submissions and forwards them to the local job service.
package bridge

import (
	"bytes"
	"context"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	"github.com/GetDexo/dexo/internal/ftp"
	"github.com/GetDexo/dexo/internal/manager"
	"github.com/GetDexo/dexo/internal/site"
	"github.com/GetDexo/dexo/internal/torrentadapter"
)

const (
	MaxMessageSize = 64 << 10
	ServiceURL     = "http://127.0.0.1:39009"
)

type Message struct {
	Type string `json:"type"`
	URL  string `json:"url,omitempty"`
	ID   string `json:"id,omitempty"`
}

type Reply struct {
	OK     bool   `json:"ok"`
	Error  string `json:"error,omitempty"`
	JobID  string `json:"job_id,omitempty"`
	State  string `json:"state,omitempty"`
	Output string `json:"output,omitempty"`
}

type Config struct {
	StateDir      string
	DownloadDir   string
	Client        *http.Client
	StartService  func(context.Context) error
	CheckSiteTool func() error
}

// Run reads browser-native length-prefixed JSON messages and responds in kind.
// It never prints diagnostics to stdout, which is reserved for the protocol.
func Run(ctx context.Context, input io.Reader, output io.Writer, cfg Config) error {
	for {
		message, err := readFrame(input)
		if errors.Is(err, io.EOF) {
			return nil
		}
		if err != nil {
			return err
		}
		var request Message
		if err := json.Unmarshal(message, &request); err != nil {
			if err := writeFrame(output, Reply{Error: "invalid JSON"}); err != nil {
				return err
			}
			continue
		}
		reply := Handle(ctx, cfg, request)
		if err := writeFrame(output, reply); err != nil {
			return err
		}
	}
}

func readFrame(r io.Reader) ([]byte, error) {
	var length [4]byte
	if _, err := io.ReadFull(r, length[:]); err != nil {
		return nil, err
	}
	size := binary.LittleEndian.Uint32(length[:])
	if size == 0 || size > MaxMessageSize {
		return nil, fmt.Errorf("invalid native message size %d", size)
	}
	message := make([]byte, size)
	_, err := io.ReadFull(r, message)
	return message, err
}

func writeFrame(w io.Writer, value Reply) error {
	data, err := json.Marshal(value)
	if err != nil {
		return err
	}
	if len(data) > MaxMessageSize {
		return errors.New("response too large")
	}
	var length [4]byte
	binary.LittleEndian.PutUint32(length[:], uint32(len(data)))
	if _, err := w.Write(length[:]); err != nil {
		return err
	}
	_, err = w.Write(data)
	return err
}

func Handle(ctx context.Context, cfg Config, message Message) Reply {
	switch message.Type {
	case "ping":
		return Reply{OK: true}
	case "enqueue", "enqueue_site", "enqueue_torrent":
		var u *url.URL
		if message.Type == "enqueue_torrent" {
			if err := torrentadapter.ValidateMagnet(message.URL); err != nil {
				return Reply{Error: err.Error()}
			}
		} else {
			var err error
			u, err = url.Parse(message.URL)
			if err != nil || u.Hostname() == "" || u.User != nil || u.Opaque != "" || u.Fragment != "" {
				return Reply{Error: "a supported file or page URL without credentials is required"}
			}
			if message.Type == "enqueue_site" && u.Scheme != "https" && u.Scheme != "http" {
				return Reply{Error: "a plain HTTP or HTTPS page URL is required"}
			}
			if message.Type == "enqueue" {
				switch u.Scheme {
				case "http", "https":
				case "ftp", "ftps", "ftpes":
					if _, err := ftp.ValidateURL(message.URL); err != nil {
						return Reply{Error: err.Error()}
					}
				default:
					return Reply{Error: "an HTTP(S), FTP(S), or FTPES file URL is required"}
				}
			}
		}
		dir := cfg.DownloadDir
		if dir == "" {
			home, err := os.UserHomeDir()
			if err != nil {
				return Reply{Error: err.Error()}
			}
			dir = filepath.Join(home, "Downloads")
		}
		if err := os.MkdirAll(dir, 0700); err != nil {
			return Reply{Error: err.Error()}
		}
		payload := map[string]any{"type": "site", "url": message.URL, "dir": dir, "playlist": false}
		if message.Type == "enqueue_torrent" {
			payload = map[string]any{"type": "torrent", "url": message.URL, "dir": dir}
		} else if message.Type == "enqueue_site" {
			check := cfg.CheckSiteTool
			if check == nil {
				check = func() error { _, err := site.FindTool("yt-dlp"); return err }
			}
			if err := check(); err != nil {
				return Reply{Error: "yt-dlp is required for page media; install it and retry"}
			}
		} else {
			name, err := manager.SuggestedFileName(u)
			if err != nil {
				return Reply{Error: err.Error()}
			}
			jobType, parts := "file", 4
			if u.Scheme == "ftp" || u.Scheme == "ftps" || u.Scheme == "ftpes" {
				jobType, parts = u.Scheme, 1
			}
			payload = map[string]any{"type": jobType, "url": message.URL, "output": filepath.Join(dir, name), "parts": parts}
		}
		var job struct {
			ID     string `json:"id"`
			State  string `json:"state"`
			Output string `json:"output"`
		}
		if err := request(ctx, cfg, "POST", "/v1/jobs", payload, &job); err != nil {
			return Reply{Error: err.Error()}
		}
		if !validID(job.ID) || (job.State != "queued" && job.State != "running") {
			return Reply{Error: "Dexo service did not confirm a queued job"}
		}
		return Reply{OK: true, JobID: job.ID, State: job.State, Output: job.Output}
	case "status":
		if !validID(message.ID) {
			return Reply{Error: "invalid job ID"}
		}
		var job struct {
			ID     string `json:"id"`
			State  string `json:"state"`
			Output string `json:"output"`
		}
		if err := request(ctx, cfg, "GET", "/v1/jobs/"+message.ID, nil, &job); err != nil {
			return Reply{Error: err.Error()}
		}
		if job.ID != message.ID || job.State == "" {
			return Reply{Error: "Dexo service returned an invalid job status"}
		}
		return Reply{OK: true, JobID: job.ID, State: job.State, Output: job.Output}
	default:
		return Reply{Error: "unknown message type"}
	}
}

func validID(id string) bool {
	if len(id) != 12 {
		return false
	}
	for _, c := range id {
		if (c < '0' || c > '9') && (c < 'a' || c > 'f') {
			return false
		}
	}
	return true
}

func request(ctx context.Context, cfg Config, method, path string, payload any, output any) error {
	dir := cfg.StateDir
	if dir == "" {
		base, err := os.UserConfigDir()
		if err != nil {
			return err
		}
		dir = filepath.Join(base, "dexo")
	}
	token, err := manager.Token(dir)
	if err != nil {
		return err
	}
	client := cfg.Client
	if client == nil {
		client = &http.Client{Timeout: 10 * time.Second}
	}
	var body []byte
	if payload != nil {
		body, err = json.Marshal(payload)
		if err != nil {
			return err
		}
	}
	call := func() (*http.Response, error) {
		req, err := http.NewRequestWithContext(ctx, method, ServiceURL+path, bytes.NewReader(body))
		if err != nil {
			return nil, err
		}
		req.Header.Set("Authorization", "Bearer "+token)
		if payload != nil {
			req.Header.Set("Content-Type", "application/json")
		}
		return client.Do(req)
	}
	resp, err := call()
	if err != nil {
		start := cfg.StartService
		if start == nil {
			start = startSiblingService
		}
		if err := start(ctx); err != nil {
			return fmt.Errorf("Dexo service unavailable: %w", err)
		}
		resp, err = call()
		if err != nil {
			return fmt.Errorf("Dexo service unavailable: %w", err)
		}
	}
	defer resp.Body.Close()
	if resp.StatusCode >= 400 {
		data, _ := io.ReadAll(io.LimitReader(resp.Body, 4096))
		return fmt.Errorf("Dexo service: %s", strings.TrimSpace(string(data)))
	}
	return json.NewDecoder(io.LimitReader(resp.Body, 64<<10)).Decode(output)
}

func startSiblingService(ctx context.Context) error {
	exe, err := os.Executable()
	if err != nil {
		return err
	}
	name := "dxo"
	if runtime.GOOS == "windows" {
		name += ".exe"
	}
	cmd := exec.CommandContext(ctx, filepath.Join(filepath.Dir(exe), name), "ps")
	cmd.Stdout = io.Discard
	cmd.Stderr = io.Discard
	return cmd.Run()
}
