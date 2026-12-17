package manager

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/GetDexo/dexo/internal/ftp"
	"github.com/GetDexo/dexo/internal/metalink"
	"github.com/GetDexo/dexo/internal/proxyhttp"
	"github.com/GetDexo/dexo/internal/secretref"
	"github.com/GetDexo/dexo/internal/sftptransfer"
	"github.com/GetDexo/dexo/internal/site"
	"github.com/GetDexo/dexo/internal/torrentadapter"
	"github.com/GetDexo/dexo/internal/transfer"
)

type State string

const (
	Queued    State = "queued"
	Running   State = "running"
	Paused    State = "paused"
	Completed State = "completed"
	Failed    State = "failed"
	Canceled  State = "canceled"
)

type Job struct {
	ID             string          `json:"id"`
	Type           string          `json:"type"`
	URL            string          `json:"url"`
	Output         string          `json:"output"`
	Category       string          `json:"category,omitempty"`
	Parts          int             `json:"parts"`
	SHA256         string          `json:"sha256,omitempty"`
	BandwidthLimit int64           `json:"bandwidth_limit,omitempty"`
	ProxyURL       string          `json:"proxy_url,omitempty"`
	Mirrors        []string        `json:"mirrors,omitempty"`
	SecretRef      string          `json:"-"` // persisted by storedJob, never returned by the API
	Metalink       []metalink.File `json:"metalink,omitempty"`
	BytesDone      int64           `json:"bytes_done"`
	TotalBytes     int64           `json:"total_bytes,omitempty"`
	Playlist       bool            `json:"playlist,omitempty"`
	Format         string          `json:"format,omitempty"`
	AudioFormat    string          `json:"audio_format,omitempty"`
	SubtitleLang   string          `json:"subtitle_lang,omitempty"`
	SubtitleFormat string          `json:"subtitle_format,omitempty"`
	AutoSubtitles  bool            `json:"auto_subtitles,omitempty"`
	MetadataOnly   bool            `json:"metadata_only,omitempty"`
	CookieBrowser  string          `json:"cookies_from_browser,omitempty"`
	Files          []string        `json:"files,omitempty"`
	SelectedFiles  []string        `json:"selected_files,omitempty"`
	NotBefore      *time.Time      `json:"not_before,omitempty"`
	State          State           `json:"state"`
	Error          string          `json:"error,omitempty"`
	CreatedAt      time.Time       `json:"created_at"`
	UpdatedAt      time.Time       `json:"updated_at"`
}

type Manager struct {
	mu                   sync.Mutex
	stopping             bool
	path                 string
	jobs                 map[string]*Job
	cancel               map[string]context.CancelFunc
	recovering           map[string]bool
	wake                 chan struct{}
	client               *http.Client
	siteRun              func(context.Context, site.Config) ([]string, error)
	torrentRun           func(context.Context, torrentadapter.Config) ([]string, error)
	ftpRun               func(context.Context, ftp.Config) error
	settings             Settings
	settingsPath         string
	globalLimiter        *transfer.BandwidthLimiter
	secrets              *secretref.Store
	pendingCredentials   map[string]pendingCredential
	pendingCredentialTTL time.Duration
}

type storedJob struct {
	Job
	SecretRef string `json:"secret_ref,omitempty"`
}

func Open(dir string) (*Manager, error) {
	if err := os.MkdirAll(dir, 0700); err != nil {
		return nil, err
	}
	m := &Manager{path: filepath.Join(dir, "jobs.json"), settingsPath: filepath.Join(dir, "settings.json"), settings: DefaultSettings(), jobs: make(map[string]*Job), cancel: make(map[string]context.CancelFunc), recovering: make(map[string]bool), wake: make(chan struct{}, 1), siteRun: site.RunWithResult, torrentRun: torrentadapter.Run, ftpRun: ftp.Download, secrets: secretref.NativeStore(), pendingCredentials: make(map[string]pendingCredential), pendingCredentialTTL: pendingCredentialTTL}
	m.globalLimiter, _ = transfer.NewDynamicBandwidthLimiter(0)
	if err := m.loadSettings(); err != nil {
		return nil, err
	}
	data, err := os.ReadFile(m.path)
	if errors.Is(err, os.ErrNotExist) {
		return m, nil
	}
	if err != nil {
		return nil, err
	}
	var jobs []*storedJob
	if err := json.Unmarshal(data, &jobs); err != nil {
		return nil, fmt.Errorf("read jobs: %w", err)
	}
	dirty := false
	for _, stored := range jobs {
		if stored == nil {
			return nil, errors.New("read jobs: invalid job record")
		}
		j := &stored.Job
		j.SecretRef = stored.SecretRef
		if !validHistoryID(j.ID) {
			return nil, errors.New("read jobs: invalid job ID")
		}
		if m.jobs[j.ID] != nil {
			return nil, fmt.Errorf("read jobs: duplicate job ID %s", j.ID)
		}
		if j.Type == "" {
			j.Type = "file"
			dirty = true
		}
		if j.SecretRef != "" {
			if j.Type != "file" && j.Type != "ftps" && j.Type != "ftpes" {
				return nil, errors.New("read jobs: credentials only supported for file and FTPS jobs")
			}
			if _, err := secretref.Parse(j.SecretRef); err != nil {
				return nil, errors.New("read jobs: invalid secret reference")
			}
		}
		if _, err := proxyhttp.Parse(j.ProxyURL); err != nil {
			return nil, fmt.Errorf("read jobs: invalid proxy for job %s: %w", j.ID, err)
		}
		if j.ProxyURL != "" && j.Type != "file" && j.Type != "metalink" {
			return nil, fmt.Errorf("read jobs: proxy is unsupported for %s job %s", j.Type, j.ID)
		}
		if len(j.Mirrors) > 0 {
			if j.Type != "file" {
				return nil, fmt.Errorf("read jobs: mirrors are unsupported for %s job %s", j.Type, j.ID)
			}
			if err := validateFileMirrors(j.URL, j.Mirrors); err != nil {
				return nil, fmt.Errorf("read jobs: invalid mirrors for job %s: %w", j.ID, err)
			}
		}
		if j.State == Running {
			j.State = Queued
			j.Error = ""
			j.BytesDone, j.TotalBytes = 0, 0
			dirty = true
		}
		m.jobs[j.ID] = j
	}
	if dirty {
		return m, m.saveLocked()
	}
	return m, nil
}

func (m *Manager) saveLocked() error {
	jobs := make([]storedJob, 0, len(m.jobs))
	for _, j := range m.jobs {
		jobs = append(jobs, storedJob{Job: *j, SecretRef: j.SecretRef})
	}
	data, err := json.MarshalIndent(jobs, "", "  ")
	if err != nil {
		return err
	}
	tmp, err := os.CreateTemp(filepath.Dir(m.path), ".jobs-*")
	if err != nil {
		return err
	}
	defer os.Remove(tmp.Name())
	if err := tmp.Chmod(0600); err != nil {
		tmp.Close()
		return err
	}
	if _, err := tmp.Write(data); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Sync(); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	return os.Rename(tmp.Name(), m.path)
}

func (m *Manager) signal() {
	select {
	case m.wake <- struct{}{}:
	default:
	}
}

func (m *Manager) Add(rawURL, output string, parts int) (Job, error) {
	return m.AddWithSHA256(rawURL, output, parts, "")
}

func (m *Manager) AddWithSHA256(rawURL, output string, parts int, sha256 string) (Job, error) {
	return m.AddFileWithLimit(rawURL, output, parts, sha256, 0)
}

func (m *Manager) AddFileWithLimit(rawURL, output string, parts int, sha256 string, bandwidthLimit int64) (Job, error) {
	return m.AddFileWithProxy(rawURL, output, parts, sha256, bandwidthLimit, "")
}

func (m *Manager) AddFileWithProxy(rawURL, output string, parts int, sha256 string, bandwidthLimit int64, proxyURL string, category ...string) (Job, error) {
	return m.addFileWithProxyAt(rawURL, output, parts, sha256, bandwidthLimit, proxyURL, firstCategory(category), nil, nil)
}

func (m *Manager) AddFileWithMirrors(rawURL, output string, parts int, sha256 string, bandwidthLimit int64, proxyURL, category string, mirrors []string) (Job, error) {
	return m.addFileWithProxyAt(rawURL, output, parts, sha256, bandwidthLimit, proxyURL, category, nil, mirrors)
}

func (m *Manager) addFileWithProxyAt(rawURL, output string, parts int, sha256 string, bandwidthLimit int64, proxyURL, category string, notBefore *time.Time, mirrors []string) (Job, error) {
	return m.addFileWithAuthAt(rawURL, output, parts, sha256, bandwidthLimit, proxyURL, category, notBefore, mirrors, "")
}

func (m *Manager) addFileWithAuthAt(rawURL, output string, parts int, sha256 string, bandwidthLimit int64, proxyURL, category string, notBefore *time.Time, mirrors []string, authRef string) (Job, error) {
	if _, err := proxyhttp.Parse(proxyURL); err != nil {
		return Job{}, err
	}
	u, err := url.Parse(rawURL)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Hostname() == "" || u.User != nil || u.Opaque != "" || u.Fragment != "" {
		return Job{}, errors.New("URL must be an absolute HTTP or HTTPS URL without embedded credentials or fragment")
	}
	if authRef != "" {
		if u.Scheme != "https" {
			return Job{}, errors.New("authenticated file downloads require HTTPS")
		}
		if _, err := secretref.Parse(authRef); err != nil {
			return Job{}, errors.New("invalid secret reference")
		}
		secret, err := m.secrets.Get(context.Background(), secretref.Ref(authRef))
		if err != nil {
			return Job{}, errors.New("credential unavailable in native vault")
		}
		clear(secret)
	}
	if err := validateFileMirrors(rawURL, mirrors); err != nil {
		return Job{}, err
	}
	if parts < 1 || parts > 32 {
		return Job{}, errors.New("parts must be between 1 and 32")
	}
	if _, err := transfer.NewBandwidthLimiter(bandwidthLimit); err != nil {
		return Job{}, err
	}
	if output == "" {
		home, err := os.UserHomeDir()
		if err != nil {
			return Job{}, fmt.Errorf("find Downloads directory: %w", err)
		}
		dir := filepath.Join(home, "Downloads")
		if err := os.MkdirAll(dir, 0700); err != nil {
			return Job{}, fmt.Errorf("create Downloads directory: %w", err)
		}
		name, err := SuggestedFileName(u)
		if err != nil {
			return Job{}, err
		}
		output = filepath.Join(dir, name)
	}
	output, err = filepath.Abs(output)
	if err != nil {
		return Job{}, err
	}
	if info, err := os.Stat(filepath.Dir(output)); err != nil || !info.IsDir() {
		return Job{}, errors.New("output directory does not exist")
	}
	if _, err := os.Stat(output); err == nil {
		return Job{}, errors.New("output already exists")
	} else if !errors.Is(err, os.ErrNotExist) {
		return Job{}, err
	}
	sha256, err = transfer.NormalizeSHA256(sha256)
	if err != nil {
		return Job{}, err
	}
	return m.enqueue(Job{Type: "file", URL: rawURL, Output: output, Category: category, Parts: parts, SHA256: sha256, BandwidthLimit: bandwidthLimit, ProxyURL: proxyURL, Mirrors: append([]string(nil), mirrors...), SecretRef: authRef, NotBefore: notBefore})
}

func (m *Manager) AddSite(rawURL, dir string, playlist bool) (Job, error) {
	return m.AddSiteWithFormat(rawURL, dir, playlist, "")
}

func (m *Manager) AddSiteWithFormat(rawURL, dir string, playlist bool, format string, category ...string) (Job, error) {
	return m.addSiteWithFormatAt(rawURL, dir, playlist, format, firstCategory(category), nil)
}

func (m *Manager) addSiteWithFormatAt(rawURL, dir string, playlist bool, format, category string, notBefore *time.Time) (Job, error) {
	return m.addSiteWithOptionsAt(rawURL, dir, playlist, format, "", category, notBefore)
}

func (m *Manager) addSiteWithOptionsAt(rawURL, dir string, playlist bool, format, audioFormat, category string, notBefore *time.Time) (Job, error) {
	return m.addSiteWithSubtitlesAt(rawURL, dir, playlist, format, audioFormat, "", "", false, category, notBefore)
}

func (m *Manager) addSiteWithSubtitlesAt(rawURL, dir string, playlist bool, format, audioFormat, subtitleLang, subtitleFormat string, autoSubtitles bool, category string, notBefore *time.Time) (Job, error) {
	return m.addSiteWithMetadataAt(rawURL, dir, playlist, format, audioFormat, subtitleLang, subtitleFormat, autoSubtitles, false, category, notBefore)
}

func (m *Manager) addSiteWithMetadataAt(rawURL, dir string, playlist bool, format, audioFormat, subtitleLang, subtitleFormat string, autoSubtitles, metadataOnly bool, category string, notBefore *time.Time) (Job, error) {
	return m.addSiteWithBrowserAt(rawURL, dir, playlist, format, audioFormat, subtitleLang, subtitleFormat, autoSubtitles, metadataOnly, "", category, notBefore)
}

func (m *Manager) addSiteWithBrowserAt(rawURL, dir string, playlist bool, format, audioFormat, subtitleLang, subtitleFormat string, autoSubtitles, metadataOnly bool, cookieBrowser, category string, notBefore *time.Time) (Job, error) {
	if dir == "" {
		return Job{}, errors.New("output directory is required")
	}
	absolute, err := filepath.Abs(dir)
	if err != nil {
		return Job{}, err
	}
	if _, err := (site.Config{URL: rawURL, Dir: absolute, Playlist: playlist, Format: format, AudioFormat: audioFormat, SubtitleLang: subtitleLang, SubtitleFormat: subtitleFormat, AutoSubtitles: autoSubtitles, MetadataOnly: metadataOnly, CookieBrowser: cookieBrowser}).Args(); err != nil {
		return Job{}, err
	}
	return m.enqueue(Job{Type: "site", URL: rawURL, Output: absolute, Category: category, Playlist: playlist, Format: format, AudioFormat: audioFormat, SubtitleLang: subtitleLang, SubtitleFormat: subtitleFormat, AutoSubtitles: autoSubtitles, MetadataOnly: metadataOnly, CookieBrowser: cookieBrowser, NotBefore: notBefore})
}

func firstCategory(values []string) string {
	if len(values) == 0 {
		return ""
	}
	return values[0]
}

// ValidateCategory accepts short labels suitable for display and persistence.
// An empty label means that the job is uncategorized.
func ValidateCategory(category string) error {
	if category == "" {
		return nil
	}
	if !utf8.ValidString(category) || utf8.RuneCountInString(category) > 48 || category != strings.TrimSpace(category) {
		return errors.New("category must be 1 to 48 characters without surrounding whitespace")
	}
	for _, r := range category {
		if !unicode.IsLetter(r) && !unicode.IsNumber(r) && r != ' ' && r != '-' && r != '_' && r != '.' {
			return errors.New("category may contain letters, numbers, spaces, hyphens, underscores, and periods only")
		}
	}
	return nil
}

func (m *Manager) enqueue(j Job) (Job, error) {
	if err := ValidateCategory(j.Category); err != nil {
		return Job{}, err
	}
	if j.NotBefore != nil {
		at := j.NotBefore.UTC()
		j.NotBefore = &at
	}
	if j.ID == "" {
		id, err := newJobID()
		if err != nil {
			return Job{}, err
		}
		j.ID = id
	}
	now := time.Now().UTC()
	j.State, j.CreatedAt, j.UpdatedAt = Queued, now, now
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.stopping {
		return Job{}, errors.New("service is shutting down")
	}
	if m.jobs[j.ID] != nil {
		return Job{}, errors.New("job ID collision")
	}
	if j.SecretRef != "" {
		if pending, known := m.pendingCredentials[j.SecretRef]; known && (!pending.active || !time.Now().Before(pending.expiresAt)) {
			return Job{}, errors.New("credential reference expired or is no longer available")
		}
	}
	m.jobs[j.ID] = &j
	if err := m.saveLocked(); err != nil {
		delete(m.jobs, j.ID)
		return Job{}, err
	}
	delete(m.pendingCredentials, j.SecretRef)
	m.signal()
	return cloneJob(j), nil
}

// BeginShutdown stops accepting new jobs while active workers drain. Their
// canceled contexts cause running jobs to return to the durable queue.
func (m *Manager) BeginShutdown() {
	m.mu.Lock()
	m.stopping = true
	m.mu.Unlock()
}

func newJobID() (string, error) {
	var b [6]byte
	if _, err := rand.Read(b[:]); err != nil {
		return "", err
	}
	return hex.EncodeToString(b[:]), nil
}

func cloneJob(j Job) Job {
	j.Files = append([]string(nil), j.Files...)
	j.SelectedFiles = append([]string(nil), j.SelectedFiles...)
	j.Mirrors = append([]string(nil), j.Mirrors...)
	if j.NotBefore != nil {
		at := *j.NotBefore
		j.NotBefore = &at
	}
	if j.Metalink != nil {
		files := make([]metalink.File, len(j.Metalink))
		copy(files, j.Metalink)
		for i := range files {
			if files[i].Size != nil {
				size := *files[i].Size
				files[i].Size = &size
			}
			files[i].Mirrors = append([]metalink.Mirror(nil), files[i].Mirrors...)
			if files[i].Pieces != nil {
				pieces := *files[i].Pieces
				pieces.Hashes = append([]string(nil), pieces.Hashes...)
				files[i].Pieces = &pieces
			}
		}
		j.Metalink = files
	}
	return j
}

func (m *Manager) List(all bool) []Job {
	m.mu.Lock()
	defer m.mu.Unlock()
	result := make([]Job, 0, len(m.jobs))
	for _, j := range m.jobs {
		if all || j.State == Queued || j.State == Running || j.State == Paused {
			result = append(result, cloneJob(*j))
		}
	}
	sort.Slice(result, func(i, j int) bool {
		if result[i].CreatedAt.Equal(result[j].CreatedAt) {
			return result[i].ID < result[j].ID
		}
		return result[i].CreatedAt.Before(result[j].CreatedAt)
	})
	return result
}

func (m *Manager) Get(id string) (Job, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	j := m.jobs[id]
	if j == nil {
		return Job{}, os.ErrNotExist
	}
	return cloneJob(*j), nil
}

func (m *Manager) Action(id, action string) (Job, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	j := m.jobs[id]
	if j == nil {
		return Job{}, os.ErrNotExist
	}
	if m.recovering[id] {
		return Job{}, errors.New("torrent recovery is in progress")
	}
	old := *j
	switch action {
	case "pause":
		if j.State != Queued && j.State != Running {
			return Job{}, fmt.Errorf("cannot pause %s job", j.State)
		}
		j.State = Paused
	case "resume", "retry":
		if action == "retry" && j.State != Failed {
			return Job{}, fmt.Errorf("cannot retry %s job", j.State)
		}
		if action == "resume" && j.State != Paused && j.State != Failed {
			return Job{}, fmt.Errorf("cannot resume %s job", j.State)
		}
		j.State = Queued
		j.Error = ""
		j.BytesDone, j.TotalBytes = 0, 0
	case "cancel":
		if j.State != Queued && j.State != Running && j.State != Paused {
			return Job{}, fmt.Errorf("cannot cancel %s job", j.State)
		}
		j.State = Canceled
		j.BytesDone = 0
	default:
		return Job{}, errors.New("unknown action")
	}
	j.UpdatedAt = time.Now().UTC()
	if err := m.saveLocked(); err != nil {
		*j = old
		return Job{}, err
	}
	if stop := m.cancel[id]; stop != nil && (action == "pause" || action == "cancel") {
		stop()
	}
	if action == "resume" || action == "retry" {
		m.signal()
	}
	if action == "cancel" && m.cancel[id] == nil {
		m.removeJobPartials(*j)
	}
	return cloneJob(*j), nil
}

func partialPath(j Job) string {
	return filepath.Join(filepath.Dir(j.Output), ".dexo-"+j.ID+".part")
}

func removePartial(j Job) {
	path := partialPath(j)
	_ = os.Remove(path)
	_ = os.Remove(path + ".json")
}

func (m *Manager) removeJobPartials(j Job) {
	if j.Type == "file" {
		removePartial(j)
		_ = os.Remove(partialPath(j) + ".multi")
		_ = os.Remove(partialPath(j) + ".multi.json")
		for i := range j.Mirrors {
			removeFileMirrorPartial(j, i+1)
		}
	} else if j.Type == "ftp" || j.Type == "ftps" || j.Type == "ftpes" {
		ftp.Cleanup(partialPath(j))
	} else if j.Type == "sftp" {
		sftptransfer.Cleanup(partialPath(j))
	} else if j.Type == "metalink" {
		for i := range j.Metalink {
			removeMetalinkFilePartials(j, i)
		}
	} else if j.Type == "torrent" {
		torrentadapter.Cleanup(filepath.Dir(m.path), j.ID, j.Output)
	}
}

func (m *Manager) Run(ctx context.Context) {
	m.runScheduler(ctx)
}

func (m *Manager) executeJob(ctx, jobCtx context.Context, job Job, stop context.CancelFunc) {
	defer m.signal()
	id := job.ID
	var err error
	var files []string
	switch job.Type {
	case "site":
		files, err = m.siteRun(jobCtx, site.Config{URL: job.URL, Dir: job.Output, Playlist: job.Playlist, Format: job.Format, AudioFormat: job.AudioFormat, SubtitleLang: job.SubtitleLang, SubtitleFormat: job.SubtitleFormat, AutoSubtitles: job.AutoSubtitles, MetadataOnly: job.MetadataOnly, CookieBrowser: job.CookieBrowser, OnProgress: func(p site.Progress) {
			m.mu.Lock()
			if current := m.jobs[id]; current != nil && current.State == Running {
				current.BytesDone, current.TotalBytes = p.Done, p.Total
			}
			m.mu.Unlock()
		}})
	case "torrent":
		files, err = m.torrentRun(jobCtx, torrentadapter.Config{ID: id, Source: job.URL, Dir: job.Output, StateDir: filepath.Dir(m.path), SelectedFiles: job.SelectedFiles, OnProgress: func(done, total int64) {
			m.mu.Lock()
			if current := m.jobs[id]; current != nil && (current.State == Running || current.State == Paused) {
				current.BytesDone, current.TotalBytes = done, total
			}
			m.mu.Unlock()
		}})
	case "file":
		client, closeClient, clientErr := proxyhttp.Client(m.client, job.ProxyURL)
		if clientErr != nil {
			err = clientErr
			break
		}
		defer closeClient()
		err = m.runFile(jobCtx, job, client)
	case "ftp", "ftps", "ftpes":
		cfg := ftp.Config{URL: job.URL, Output: job.Output, ResumePath: partialPath(job), OnProgress: func(done, total int64) {
			m.mu.Lock()
			if current := m.jobs[id]; current != nil && (current.State == Running || current.State == Paused) {
				current.BytesDone, current.TotalBytes = done, total
			}
			m.mu.Unlock()
		}}
		if job.SecretRef != "" {
			secret, getErr := m.secrets.Get(jobCtx, secretref.Ref(job.SecretRef))
			if getErr != nil {
				err = errors.New("credential unavailable in native vault")
				break
			}
			var credential BasicCredential
			decodeErr := json.Unmarshal(secret, &credential)
			clear(secret)
			if decodeErr != nil || validateBasicCredential(credential.Username, credential.Password) != nil {
				err = errors.New("invalid credential in native vault")
				break
			}
			cfg.Username, cfg.Password = credential.Username, credential.Password
		}
		err = m.ftpRun(jobCtx, cfg)
	case "sftp":
		err = sftptransfer.Download(jobCtx, sftptransfer.Config{URL: job.URL, Output: job.Output, ResumePath: partialPath(job), OnProgress: func(done, total int64) {
			m.mu.Lock()
			if current := m.jobs[id]; current != nil && (current.State == Running || current.State == Paused) {
				current.BytesDone, current.TotalBytes = done, total
			}
			m.mu.Unlock()
		}})
	case "metalink":
		files, err = m.runMetalink(jobCtx, job)
	default:
		err = fmt.Errorf("unknown job type %q", job.Type)
	}
	stop()
	m.mu.Lock()
	delete(m.cancel, id)
	current := m.jobs[id]
	if current.State == Canceled && err != nil {
		m.removeJobPartials(*current)
	}
	if err == nil && (current.State == Paused || current.State == Canceled || current.State == Queued) {
		// The transfer published just before the control action arrived.
		current.State = Completed
		current.Files = files
		current.UpdatedAt = time.Now().UTC()
		_ = m.saveLocked()
	} else if current.State == Running {
		if err == nil {
			current.State = Completed
			current.Files = files
		} else if ctx.Err() != nil {
			current.State = Queued
		} else {
			current.State = Failed
			current.Error = err.Error()
		}
		current.UpdatedAt = time.Now().UTC()
		_ = m.saveLocked()
	} else if current.State == Paused || current.State == Canceled {
		current.UpdatedAt = time.Now().UTC()
		_ = m.saveLocked()
	}
	m.mu.Unlock()
}
