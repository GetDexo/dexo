package main

import (
	"bytes"
	"context"
	"encoding/hex"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	"github.com/GetDexo/dexo/internal/desktop"
	"github.com/GetDexo/dexo/internal/manager"
	"github.com/GetDexo/dexo/internal/proxyhttp"
	"github.com/GetDexo/dexo/internal/secretref"
	"github.com/GetDexo/dexo/internal/site"
	"github.com/GetDexo/dexo/internal/torrentadapter"
	"github.com/GetDexo/dexo/internal/transfer"
	"github.com/GetDexo/dexo/internal/ui"
	"github.com/GetDexo/dexo/internal/uibootstrap"
	"github.com/GetDexo/dexo/internal/updatecheck"
	"github.com/GetDexo/dexo/internal/updateprepare"
)

const address = "127.0.0.1:39009"

var version = "dev"

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	defer stop()
	if err := run(ctx, os.Args[1:]); err != nil {
		fmt.Fprintln(os.Stderr, "dxo:", err)
		os.Exit(1)
	}
}

func run(ctx context.Context, args []string) error {
	if len(args) == 0 {
		return usage()
	}
	if args[0] == "update" {
		return runUpdate(ctx, args[1:], os.Stdout, updatecheck.Check)
	}
	dir, err := stateDir()
	if err != nil {
		return err
	}
	switch args[0] {
	case "version", "--version":
		fmt.Println("dxo", version)
		return nil
	case "help", "--help", "-h":
		fmt.Println("Dexo download manager")
		fmt.Println(usageText)
		return nil
	case "doctor":
		if len(args) != 1 {
			return usage()
		}
		return runDoctor(ctx, dir, os.Stdout, defaultDoctorEnv())
	case "serve":
		return serve(ctx, dir)
	case "shutdown":
		if len(args) != 1 {
			return usage()
		}
		if err := shutdownService(ctx, dir); err != nil {
			return err
		}
		fmt.Println("Dexo service stopped; active downloads remain queued for the next start.")
		return nil
	case "ui":
		window := len(args) == 2 && args[1] == "-window"
		if len(args) > 2 || (len(args) == 2 && !window) {
			return usage()
		}
		token, err := manager.Token(dir)
		if err != nil {
			return err
		}
		if err := ensureService(ctx, dir, token); err != nil {
			return err
		}
		var launch struct {
			Code string `json:"code"`
		}
		if err := requestWithToken(ctx, token, http.MethodPost, "/v1/ui/bootstrap", nil, &launch); err != nil {
			return err
		}
		if len(launch.Code) != 64 {
			return errors.New("service returned an invalid UI launch code")
		}
		if _, err := hex.DecodeString(launch.Code); err != nil {
			return errors.New("service returned an invalid UI launch code")
		}
		url := uiLaunchURL(launch.Code)
		if window {
			opened, err := desktop.OpenWindow(url)
			if err != nil {
				fmt.Fprintln(os.Stderr, "dxo: app window unavailable:", err)
			}
			if opened {
				fmt.Println("Opened Dexo app window at http://" + address + "/ui/")
				return nil
			}
		}
		if err := openBrowser(url); err != nil {
			return fmt.Errorf("open browser: %w; open %s manually", err, url)
		}
		fmt.Println("Opened Dexo UI at http://" + address + "/ui/")
		return nil
	case "add":
		f := flag.NewFlagSet("add", flag.ContinueOnError)
		jobType := f.String("type", "file", "file, site, metalink, torrent, ftp, ftps, ftpes, or sftp")
		output := f.String("o", "", "destination file (HTTP file jobs default to Downloads)")
		directory := f.String("dir", ".", "site, Metalink, or torrent output directory")
		playlist := f.Bool("playlist", false, "download a site playlist")
		format := f.String("format", "", "yt-dlp format ID for a site job")
		audioFormat := f.String("audio-format", "", "extract site audio as best, mp3, m4a, opus, or another supported format (requires FFmpeg)")
		subtitleLang := f.String("subtitle-lang", "", "download site subtitles for one language tag, such as en or pt-BR")
		subtitleFormat := f.String("subtitle-format", "", "preferred subtitle format: best, srt, vtt, or ass")
		autoSubtitles := f.Bool("auto-subs", false, "include automatically generated captions for the selected language")
		metadataOnly := f.Bool("metadata-only", false, "save site metadata as a JSON file without downloading media")
		cookieBrowser := f.String("cookies-from-browser", "", "read site cookies from this browser at run time (explicit opt-in)")
		parts := f.Int("parts", 4, "maximum HTTP connections")
		limitBPS := f.Int64("limit-bps", 0, "maximum aggregate bytes per second (0 = unlimited)")
		proxyURL := f.String("proxy", "", "HTTP or HTTPS proxy URL for file and Metalink jobs")
		var mirrors []string
		var selectedFiles []string
		f.Func("file", "select a path from inspected torrent metadata (repeatable)", func(value string) error {
			selectedFiles = append(selectedFiles, value)
			return nil
		})
		f.Func("mirror", "additional HTTP or HTTPS mirror URL for a file (repeatable)", func(value string) error {
			mirrors = append(mirrors, value)
			return nil
		})
		category := f.String("category", "", "optional category label")
		notBefore := f.String("not-before", "", "start after this RFC3339 time")
		sha256 := f.String("sha256", "", "expected SHA-256 hex digest for a file")
		authBasic := f.Bool("auth-basic", false, "prompt for HTTPS Basic credentials and save them in the native vault")
		authFTPS := f.Bool("auth-ftps", false, "prompt for FTPS credentials and save them in the native vault")
		jsonOutput := f.Bool("json", false, "print JSON")
		if err := f.Parse(args[1:]); err != nil {
			return err
		}
		if f.NArg() != 1 {
			return usage()
		}
		if *limitBPS < 0 {
			return errors.New("limit-bps must be non-negative")
		}
		if len(selectedFiles) > 0 && *jobType != "torrent" {
			return errors.New("-file is available for torrent jobs only")
		}
		if *audioFormat != "" && *jobType != "site" {
			return errors.New("-audio-format is available for site jobs only")
		}
		if (*subtitleLang != "" || *subtitleFormat != "" || *autoSubtitles) && *jobType != "site" {
			return errors.New("subtitle options are available for site jobs only")
		}
		if *metadataOnly && *jobType != "site" {
			return errors.New("-metadata-only is available for site jobs only")
		}
		if *cookieBrowser != "" && *jobType != "site" {
			return errors.New("-cookies-from-browser is available for site jobs only")
		}
		partsExplicit := false
		f.Visit(func(item *flag.Flag) {
			if item.Name == "parts" {
				partsExplicit = true
			}
		})
		payload := map[string]any{"type": *jobType, "url": f.Arg(0)}
		if *category != "" {
			payload["category"] = *category
		}
		if *notBefore != "" {
			payload["not_before"] = *notBefore
		}
		switch *jobType {
		case "file":
			if *format != "" {
				return errors.New("-format is available for site jobs only")
			}
			if *output != "" {
				absolute, err := filepath.Abs(*output)
				if err != nil {
					return err
				}
				payload["output"] = absolute
			}
			payload["parts"], payload["sha256"], payload["bandwidth_limit"], payload["proxy_url"] = *parts, *sha256, *limitBPS, *proxyURL
			if len(mirrors) > 0 {
				payload["mirrors"] = mirrors
			}
		case "site":
			if len(mirrors) > 0 {
				return errors.New("-mirror is available for HTTP file jobs only")
			}
			if *limitBPS != 0 || *proxyURL != "" {
				return errors.New("bandwidth limit and proxy are available for HTTP file and Metalink jobs only")
			}
			if *output != "" {
				return errors.New("site jobs use -dir DIRECTORY, not -o")
			}
			if *sha256 != "" {
				return errors.New("SHA-256 verification is available for file jobs only")
			}
			absolute, err := filepath.Abs(*directory)
			if err != nil {
				return err
			}
			payload["dir"], payload["playlist"] = absolute, *playlist
			payload["format"] = *format
			payload["audio_format"] = *audioFormat
			payload["subtitle_lang"], payload["subtitle_format"], payload["auto_subtitles"] = *subtitleLang, *subtitleFormat, *autoSubtitles
			payload["metadata_only"] = *metadataOnly
			payload["cookies_from_browser"] = *cookieBrowser
		case "metalink":
			if len(mirrors) > 0 {
				return errors.New("-mirror is available for HTTP file jobs only")
			}
			if *output != "" || *playlist || *sha256 != "" || *format != "" {
				return errors.New("metalink jobs use -dir and -parts; -o, -playlist, and -sha256 are not supported")
			}
			absolute, err := filepath.Abs(*directory)
			if err != nil {
				return err
			}
			payload["dir"], payload["parts"], payload["bandwidth_limit"], payload["proxy_url"] = absolute, *parts, *limitBPS, *proxyURL
		case "torrent":
			if len(mirrors) > 0 {
				return errors.New("-mirror is available for HTTP file jobs only")
			}
			if *output != "" || *playlist || *sha256 != "" || *format != "" || *limitBPS != 0 || *proxyURL != "" || partsExplicit {
				return errors.New("torrent jobs use -dir; -o, -playlist, -sha256, -format, -limit-bps, -proxy, and -parts are unsupported")
			}
			absolute, err := filepath.Abs(*directory)
			if err != nil {
				return err
			}
			payload["dir"] = absolute
			if len(selectedFiles) > 0 {
				source := f.Arg(0)
				if !torrentadapter.IsMagnet(source) {
					var err error
					source, err = filepath.Abs(source)
					if err != nil {
						return err
					}
				}
				var preview torrentadapter.Preview
				if torrentadapter.IsMagnet(source) {
					if err := request(ctx, dir, "GET", "/v1/torrent/files?source="+url.QueryEscape(source), nil, &preview); err != nil {
						return err
					}
				} else {
					var err error
					preview, err = torrentadapter.PreviewLocal(source)
					if err != nil {
						return err
					}
				}
				payload["url"] = source
				payload["selected_files"] = selectedFiles
				payload["info_hash"] = preview.InfoHash
				if preview.MetadataID != "" {
					payload["metadata_id"] = preview.MetadataID
				}
			} else if !torrentadapter.IsMagnet(f.Arg(0)) {
				source, err := filepath.Abs(f.Arg(0))
				if err != nil {
					return err
				}
				payload["url"] = source
			}
		case "ftp", "ftps", "ftpes", "sftp":
			if len(mirrors) > 0 {
				return errors.New("-mirror is available for HTTP file jobs only")
			}
			if *output == "" || *playlist || *sha256 != "" || *format != "" || *limitBPS != 0 || *proxyURL != "" || (partsExplicit && *parts != 1) {
				return errors.New("FTP, FTPS, and SFTP jobs require -o FILE and use one connection; -playlist, -sha256, -format, -limit-bps, and -proxy are unsupported")
			}
			absolute, err := filepath.Abs(*output)
			if err != nil {
				return err
			}
			payload["output"], payload["parts"] = absolute, 1
		default:
			return errors.New("type must be file, site, metalink, torrent, ftp, ftps, ftpes, or sftp")
		}
		var authRef secretref.Ref
		if *authBasic && *authFTPS {
			return errors.New("choose only one authentication option")
		}
		if *authBasic {
			if *jobType != "file" {
				return errors.New("-auth-basic is available for HTTPS file jobs only")
			}
			u, err := url.Parse(f.Arg(0))
			if err != nil || u.Scheme != "https" || u.User != nil {
				return errors.New("-auth-basic requires an HTTPS URL without embedded credentials")
			}
			authRef, err = captureBasicCredential(ctx)
			if err != nil {
				return err
			}
			payload["secret_ref"] = string(authRef)
		}
		if *authFTPS {
			if *jobType != "ftps" && *jobType != "ftpes" {
				return errors.New("-auth-ftps is available for FTPS jobs only")
			}
			u, err := url.Parse(f.Arg(0))
			if err != nil || u.Scheme != *jobType || u.User != nil {
				return errors.New("-auth-ftps requires a matching ftps:// or ftpes:// URL without embedded credentials")
			}
			authRef, err = captureFTPSCredential(ctx)
			if err != nil {
				return err
			}
			payload["secret_ref"] = string(authRef)
		}
		var j manager.Job
		if err := request(ctx, dir, "POST", "/v1/jobs", payload, &j); err != nil {
			return err
		}
		if *jsonOutput {
			return json.NewEncoder(os.Stdout).Encode(j)
		}
		fmt.Printf("%s\t%s\t%s\n", j.ID, j.State, j.Output)
	case "batch":
		return runBatch(ctx, dir, args[1:])
	case "ps":
		f := flag.NewFlagSet("ps", flag.ContinueOnError)
		all := f.Bool("a", false, "include finished jobs")
		allLong := f.Bool("all", false, "include finished jobs")
		jsonOutput := f.Bool("json", false, "print JSON")
		if err := f.Parse(args[1:]); err != nil {
			return err
		}
		if f.NArg() != 0 {
			return usage()
		}
		path := "/v1/jobs"
		if *all || *allLong {
			path += "?all=true"
		}
		var jobs []manager.Job
		if err := request(ctx, dir, "GET", path, nil, &jobs); err != nil {
			return err
		}
		if *jsonOutput {
			return json.NewEncoder(os.Stdout).Encode(jobs)
		}
		fmt.Println("ID\tSTATE\tPROGRESS\tOUTPUT")
		for _, j := range jobs {
			fmt.Printf("%s\t%s\t%s\t%s\n", j.ID, j.State, progressText(j), j.Output)
		}
	case "inspect":
		if len(args) != 2 {
			return usage()
		}
		var j manager.Job
		if err := request(ctx, dir, "GET", "/v1/jobs/"+args[1], nil, &j); err != nil {
			return err
		}
		data, _ := json.MarshalIndent(j, "", "  ")
		fmt.Println(string(data))
	case "watch":
		if len(args) != 2 {
			return usage()
		}
		ticker := time.NewTicker(time.Second)
		defer ticker.Stop()
		last := ""
		for {
			var j manager.Job
			if err := request(ctx, dir, "GET", "/v1/jobs/"+args[1], nil, &j); err != nil {
				return err
			}
			line := fmt.Sprintf("%s\t%s\t%s\t%s", j.ID, j.State, progressText(j), j.Output)
			if j.Error != "" {
				line += "\t" + j.Error
			}
			if line != last {
				fmt.Println(line)
				last = line
			}
			if j.State == manager.Completed || j.State == manager.Failed || j.State == manager.Canceled {
				if j.State == manager.Failed {
					return fmt.Errorf("job %s failed: %s", j.ID, j.Error)
				}
				return nil
			}
			select {
			case <-ctx.Done():
				return ctx.Err()
			case <-ticker.C:
			}
		}
	case "pause", "resume", "retry", "cancel":
		if len(args) != 2 {
			return usage()
		}
		var j manager.Job
		if err := request(ctx, dir, "POST", "/v1/jobs/"+args[1]+"/"+args[0], nil, &j); err != nil {
			return err
		}
		fmt.Printf("%s\t%s\n", j.ID, j.State)
	case "recover":
		f := flag.NewFlagSet("recover", flag.ContinueOnError)
		legacyRoot := f.String("legacy-root", "", "exact old output directory shown by dxo inspect")
		to := f.String("to", "", "existing destination parent with enough free space")
		if err := f.Parse(args[1:]); err != nil {
			return err
		}
		if f.NArg() != 1 || *legacyRoot == "" || *to == "" {
			return errors.New("usage: dxo recover -legacy-root /old/output/JOB_ID -to /new/output JOB_ID")
		}
		var j manager.Job
		if err := request(ctx, dir, "POST", "/v1/jobs/"+f.Arg(0)+"/recover", map[string]string{"legacy_root": *legacyRoot, "destination_dir": *to}, &j); err != nil {
			return err
		}
		fmt.Printf("Copied legacy data for %s to %s; run dxo resume %s to verify pieces and continue. The original files were kept.\n", j.ID, filepath.Join(j.Output, j.ID), j.ID)
	case "rm":
		if len(args) != 2 {
			return usage()
		}
		if err := request(ctx, dir, "DELETE", "/v1/jobs/"+args[1], nil, nil); err != nil {
			return err
		}
		fmt.Printf("Removed job %s; downloaded files were kept.\n", args[1])
	case "get":
		f := flag.NewFlagSet("get", flag.ContinueOnError)
		output := f.String("o", "", "destination file")
		parts := f.Int("parts", 4, "maximum HTTP connections")
		sha256 := f.String("sha256", "", "expected SHA-256 hex digest")
		limitBPS := f.Int64("limit-bps", 0, "maximum bytes per second (0 = unlimited)")
		proxyURL := f.String("proxy", "", "HTTP or HTTPS proxy URL")
		if err := f.Parse(args[1:]); err != nil {
			return err
		}
		if f.NArg() != 1 {
			return usage()
		}
		client, closeProxy, err := proxyhttp.Client(nil, *proxyURL)
		if err != nil {
			return err
		}
		defer closeProxy()
		if err := transfer.Download(ctx, transfer.Config{URL: f.Arg(0), Output: *output, Parts: *parts, ExpectedSHA256: *sha256, BandwidthLimit: *limitBPS, Client: client}); err != nil {
			return err
		}
		fmt.Println(*output)
	case "site":
		f := flag.NewFlagSet("site", flag.ContinueOnError)
		output := f.String("dir", ".", "output directory")
		playlist := f.Bool("playlist", false, "download a playlist")
		format := f.String("format", "", "yt-dlp format ID")
		audioFormat := f.String("audio-format", "", "extract audio in the selected format (requires FFmpeg)")
		subtitleLang := f.String("subtitle-lang", "", "download subtitles for one language tag")
		subtitleFormat := f.String("subtitle-format", "", "preferred subtitle format: best, srt, vtt, or ass")
		autoSubtitles := f.Bool("auto-subs", false, "include automatically generated captions for the selected language")
		metadataOnly := f.Bool("metadata-only", false, "save metadata JSON without downloading media")
		cookieBrowser := f.String("cookies-from-browser", "", "read site cookies from this browser at run time (explicit opt-in)")
		if err := f.Parse(args[1:]); err != nil {
			return err
		}
		if f.NArg() != 1 {
			return usage()
		}
		return site.Run(ctx, site.Config{URL: f.Arg(0), Dir: *output, Playlist: *playlist, Format: *format, AudioFormat: *audioFormat, SubtitleLang: *subtitleLang, SubtitleFormat: *subtitleFormat, AutoSubtitles: *autoSubtitles, MetadataOnly: *metadataOnly, CookieBrowser: *cookieBrowser})
	case "formats":
		f := flag.NewFlagSet("formats", flag.ContinueOnError)
		cookieBrowser := f.String("cookies-from-browser", "", "read site cookies from this browser (explicit opt-in)")
		if err := f.Parse(args[1:]); err != nil {
			return err
		}
		if f.NArg() != 1 {
			return usage()
		}
		var result struct {
			Text string `json:"text"`
		}
		path := "/v1/site/formats?url=" + url.QueryEscape(f.Arg(0))
		if *cookieBrowser != "" {
			if err := site.ValidateCookieBrowser(*cookieBrowser); err != nil {
				return err
			}
			path += "&cookies_from_browser=" + url.QueryEscape(*cookieBrowser)
		}
		if err := request(ctx, dir, "GET", path, nil, &result); err != nil {
			return err
		}
		fmt.Print(result.Text)
	case "torrent":
		if len(args) != 3 || args[1] != "files" {
			return usage()
		}
		var preview torrentadapter.Preview
		if torrentadapter.IsMagnet(args[2]) {
			if err := request(ctx, dir, "GET", "/v1/torrent/files?source="+url.QueryEscape(args[2]), nil, &preview); err != nil {
				return err
			}
		} else {
			var err error
			preview, err = torrentadapter.PreviewLocal(args[2])
			if err != nil {
				return err
			}
		}
		fmt.Printf("Info hash: %s\n", preview.InfoHash)
		for _, file := range preview.Files {
			fmt.Printf("%d\t%s\n", file.Length, file.Path)
		}
	case "settings":
		f := flag.NewFlagSet("settings", flag.ContinueOnError)
		maxConcurrent := f.Int("max-concurrent", 0, "maximum simultaneous jobs (1 to 16)")
		perHost := f.Int("per-host", 0, "maximum simultaneous jobs per host")
		globalLimitBPS := f.Int64("global-limit-bps", 0, "aggregate HTTP download limit in bytes per second (0 is unlimited)")
		jsonOutput := f.Bool("json", false, "print JSON")
		if err := f.Parse(args[1:]); err != nil {
			return err
		}
		if f.NArg() != 0 {
			return usage()
		}
		var current struct {
			MaxConcurrent        int   `json:"max_concurrent"`
			PerHost              int   `json:"per_host"`
			GlobalBandwidthLimit int64 `json:"global_bandwidth_limit"`
		}
		if err := request(ctx, dir, "GET", "/v1/settings", nil, &current); err != nil {
			return err
		}
		changed := false
		f.Visit(func(item *flag.Flag) {
			switch item.Name {
			case "max-concurrent":
				current.MaxConcurrent, changed = *maxConcurrent, true
			case "per-host":
				current.PerHost, changed = *perHost, true
			case "global-limit-bps":
				current.GlobalBandwidthLimit, changed = *globalLimitBPS, true
			}
		})
		if changed {
			if current.MaxConcurrent < 1 || current.MaxConcurrent > 16 || current.PerHost < 1 || current.PerHost > current.MaxConcurrent {
				return errors.New("settings require 1 <= per-host <= max-concurrent <= 16")
			}
			if current.GlobalBandwidthLimit < 0 {
				return errors.New("global-limit-bps must be non-negative")
			}
			if err := request(ctx, dir, "PUT", "/v1/settings", current, &current); err != nil {
				return err
			}
		}
		if *jsonOutput {
			return json.NewEncoder(os.Stdout).Encode(current)
		}
		fmt.Printf("MAX_CONCURRENT\tPER_HOST\tGLOBAL_LIMIT_BPS\n%d\t%d\t%d\n", current.MaxConcurrent, current.PerHost, current.GlobalBandwidthLimit)
	default:
		return usage()
	}
	return nil
}

func progressText(j manager.Job) string {
	if j.TotalBytes > 0 {
		return fmt.Sprintf("%d/%d", j.BytesDone, j.TotalBytes)
	}
	if j.BytesDone > 0 {
		return fmt.Sprintf("%d/?", j.BytesDone)
	}
	return "-"
}

func stateDir() (string, error) {
	if value := os.Getenv("DEXO_HOME"); value != "" {
		return value, nil
	}
	base, err := os.UserConfigDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(base, "dexo"), nil
}

func serve(ctx context.Context, dir string) error {
	listener, err := net.Listen("tcp", address)
	if err != nil {
		return fmt.Errorf("service listen: %w", err)
	}
	return serveOnListener(ctx, dir, listener)
}

func serveOnListener(ctx context.Context, dir string, listener net.Listener) error {
	defer listener.Close()
	token, err := manager.Token(dir)
	if err != nil {
		return err
	}
	m, err := manager.Open(dir)
	if err != nil {
		return err
	}
	serviceCtx, stopService := context.WithCancel(ctx)
	defer stopService()
	runnerDone := make(chan struct{})
	go func() { m.Run(serviceCtx); close(runnerDone) }()
	mux := http.NewServeMux()
	mux.Handle("/v1/ui/", uibootstrap.New(token, "http://"+address).Handler())
	mux.Handle("GET /v1/update/check", updateCheckHandler(token, version, updatecheck.Check))
	mux.Handle("POST /v1/update/install", updateInstallHandler(token, version, updatecheck.Check, requireManagedInstall, updateprepare.Prepare, func(prepared updateprepare.Prepared, target string) (string, error) {
		result, err := startUpdateInstaller(prepared, target)
		return result.Path, err
	}, func() {
		m.BeginShutdown()
		stopService()
		<-runnerDone
	}))
	mux.Handle("/v1/", manager.Handler(m, token, func() {
		stopService()
		<-runnerDone
	}))
	mux.Handle("/ui", ui.Handler())
	mux.Handle("/ui/", ui.Handler())
	server := &http.Server{Handler: mux, ReadHeaderTimeout: 5 * time.Second}
	shutdownDone := make(chan struct{})
	go func() {
		defer close(shutdownDone)
		<-serviceCtx.Done()
		<-runnerDone
		shutdown, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		_ = server.Shutdown(shutdown)
	}()
	err = server.Serve(listener)
	stopService()
	<-runnerDone
	if errors.Is(err, http.ErrServerClosed) {
		<-shutdownDone
		return nil
	}
	return err
}

func shutdownService(ctx context.Context, dir string) error {
	if _, err := os.Stat(filepath.Join(dir, "token")); errors.Is(err, os.ErrNotExist) {
		return errors.New("service is not running")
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
	if !ready {
		return errors.New("service is not running")
	}
	return requestWithToken(ctx, token, "POST", "/v1/shutdown", nil, nil)
}

func request(ctx context.Context, dir, method, path string, payload any, output any) error {
	token, err := manager.Token(dir)
	if err != nil {
		return err
	}
	if err := ensureService(ctx, dir, token); err != nil {
		return err
	}
	return requestWithToken(ctx, token, method, path, payload, output)
}

func requestWithToken(ctx context.Context, token, method, path string, payload any, output any) error {
	var body io.Reader
	if payload != nil {
		data, err := json.Marshal(payload)
		if err != nil {
			return err
		}
		body = bytes.NewReader(data)
	}
	req, err := http.NewRequestWithContext(ctx, method, "http://"+address+path, body)
	if err != nil {
		return err
	}
	req.Header.Set("Authorization", "Bearer "+token)
	if payload != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	client := &http.Client{Timeout: 35 * time.Second}
	resp, err := client.Do(req)
	if err != nil {
		return fmt.Errorf("service unavailable: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode >= 400 {
		message, _ := io.ReadAll(io.LimitReader(resp.Body, 4096))
		return errors.New(strings.TrimSpace(string(message)))
	}
	if output == nil {
		return nil
	}
	return json.NewDecoder(resp.Body).Decode(output)
}

func ensureService(ctx context.Context, dir, token string) error {
	ready, err := serviceReady(ctx, token)
	if err != nil || ready {
		return err
	}
	exe, err := os.Executable()
	if err != nil {
		return err
	}
	log, err := os.OpenFile(filepath.Join(dir, "service.log"), os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0600)
	if err != nil {
		return err
	}
	cmd := exec.Command(exe, "serve")
	cmd.Stdout, cmd.Stderr = log, log
	if err := cmd.Start(); err != nil {
		log.Close()
		return fmt.Errorf("start service: %w", err)
	}
	_ = cmd.Process.Release()
	_ = log.Close()
	deadline := time.NewTimer(3 * time.Second)
	defer deadline.Stop()
	tick := time.NewTicker(50 * time.Millisecond)
	defer tick.Stop()
	for {
		ready, err := serviceReady(ctx, token)
		if err != nil || ready {
			return err
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-deadline.C:
			return fmt.Errorf("service did not start; see %s", filepath.Join(dir, "service.log"))
		case <-tick.C:
		}
	}
}

func serviceReady(ctx context.Context, token string) (bool, error) {
	req, err := http.NewRequestWithContext(ctx, "GET", "http://"+address+"/v1/jobs", nil)
	if err != nil {
		return false, err
	}
	req.Header.Set("Authorization", "Bearer "+token)
	resp, err := (&http.Client{Timeout: time.Second}).Do(req)
	if err != nil {
		return false, nil
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return false, fmt.Errorf("port %s is occupied by another service or Dexo has a different token", address)
	}
	return true, nil
}

func openBrowser(url string) error {
	var cmd *exec.Cmd
	switch runtime.GOOS {
	case "darwin":
		cmd = exec.Command("open", url)
	case "windows":
		cmd = exec.Command("rundll32", "url.dll,FileProtocolHandler", url)
	default:
		cmd = exec.Command("xdg-open", url)
	}
	return cmd.Run()
}

func uiLaunchURL(code string) string {
	return "http://" + address + "/ui/#code=" + code
}

func usage() error {
	return errors.New(usageText)
}

const usageText = "usage: dxo add [-type file [-o FILE] [-parts N] [-sha256 HEX] [-limit-bps N] [-proxy URL] [-mirror URL ...] [-auth-basic] | -type ftps|ftpes -o FILE [-auth-ftps] | -type site [-dir DIR] [-playlist] [-format ID] [-audio-format FORMAT] [-subtitle-lang LANG] [-subtitle-format FORMAT] [-auto-subs] [-metadata-only] [-cookies-from-browser BROWSER] | -type metalink [-dir DIR] [-parts N] [-limit-bps N] [-proxy URL] | -type torrent [-dir DIR] [-file PATH ...] | -type ftp|sftp -o FILE] [-category NAME] [-not-before RFC3339] [-json] URL | torrent files LOCAL.torrent|MAGNET | batch [-dir DIR] [-parts N] [-category NAME] [-not-before RFC3339] [-json] FILE|- | ps [-a|--all] [-json] | inspect ID | watch ID | pause ID | resume ID | recover -legacy-root OLD_JOB_DIR -to NEW_PARENT ID | retry ID | cancel ID | rm ID | settings [-max-concurrent N] [-per-host N] [-global-limit-bps N] [-json] | ui [-window] | get -o FILE [-sha256 HEX] [-limit-bps N] [-proxy URL] URL | site [-format ID] [-audio-format FORMAT] [-subtitle-lang LANG] [-subtitle-format FORMAT] [-auto-subs] [-metadata-only] [-cookies-from-browser BROWSER] URL | formats [-cookies-from-browser BROWSER] URL | serve | shutdown | doctor | update check [-json] | update prepare [-dir DIR] | update install [-dir DIR] [-to DIR] | version"
