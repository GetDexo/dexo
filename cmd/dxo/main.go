package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	"github.com/GetDexo/dexo/internal/manager"
	"github.com/GetDexo/dexo/internal/site"
	"github.com/GetDexo/dexo/internal/transfer"
	"github.com/GetDexo/dexo/internal/ui"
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
	case "serve":
		return serve(ctx, dir)
	case "ui":
		token, err := manager.Token(dir)
		if err != nil {
			return err
		}
		if err := ensureService(ctx, dir, token); err != nil {
			return err
		}
		url := "http://" + address + "/ui/#token=" + token
		if err := openBrowser(url); err != nil {
			return fmt.Errorf("open browser: %w; open %s manually", err, url)
		}
		fmt.Println("Opened Dexo UI at http://" + address + "/ui/")
		return nil
	case "add":
		f := flag.NewFlagSet("add", flag.ContinueOnError)
		jobType := f.String("type", "file", "file, site, or metalink")
		output := f.String("o", "", "destination file")
		directory := f.String("dir", ".", "site output directory")
		playlist := f.Bool("playlist", false, "download a site playlist")
		parts := f.Int("parts", 4, "maximum HTTP connections")
		sha256 := f.String("sha256", "", "expected SHA-256 hex digest for a file")
		jsonOutput := f.Bool("json", false, "print JSON")
		if err := f.Parse(args[1:]); err != nil {
			return err
		}
		if f.NArg() != 1 {
			return usage()
		}
		payload := map[string]any{"type": *jobType, "url": f.Arg(0)}
		switch *jobType {
		case "file":
			if *output == "" {
				return errors.New("add --type file requires -o FILE")
			}
			absolute, err := filepath.Abs(*output)
			if err != nil {
				return err
			}
			payload["output"], payload["parts"], payload["sha256"] = absolute, *parts, *sha256
		case "site":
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
		case "metalink":
			if *output != "" || *playlist || *sha256 != "" {
				return errors.New("metalink jobs use -dir and -parts; -o, -playlist, and -sha256 are not supported")
			}
			absolute, err := filepath.Abs(*directory)
			if err != nil {
				return err
			}
			payload["dir"], payload["parts"] = absolute, *parts
		default:
			return errors.New("type must be file, site, or metalink")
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
	case "pause", "resume", "cancel":
		if len(args) != 2 {
			return usage()
		}
		var j manager.Job
		if err := request(ctx, dir, "POST", "/v1/jobs/"+args[1]+"/"+args[0], nil, &j); err != nil {
			return err
		}
		fmt.Printf("%s\t%s\n", j.ID, j.State)
	case "get":
		f := flag.NewFlagSet("get", flag.ContinueOnError)
		output := f.String("o", "", "destination file")
		parts := f.Int("parts", 4, "maximum HTTP connections")
		sha256 := f.String("sha256", "", "expected SHA-256 hex digest")
		if err := f.Parse(args[1:]); err != nil {
			return err
		}
		if f.NArg() != 1 {
			return usage()
		}
		if err := transfer.Download(ctx, transfer.Config{URL: f.Arg(0), Output: *output, Parts: *parts, ExpectedSHA256: *sha256}); err != nil {
			return err
		}
		fmt.Println(*output)
	case "site":
		f := flag.NewFlagSet("site", flag.ContinueOnError)
		output := f.String("dir", ".", "output directory")
		playlist := f.Bool("playlist", false, "download a playlist")
		if err := f.Parse(args[1:]); err != nil {
			return err
		}
		if f.NArg() != 1 {
			return usage()
		}
		return site.Run(ctx, site.Config{URL: f.Arg(0), Dir: *output, Playlist: *playlist})
	default:
		return usage()
	}
	return nil
}

func progressText(j manager.Job) string {
	if j.Type != "file" {
		return "-"
	}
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
	defer listener.Close()
	token, err := manager.Token(dir)
	if err != nil {
		return err
	}
	m, err := manager.Open(dir)
	if err != nil {
		return err
	}
	mux := http.NewServeMux()
	mux.Handle("/v1/", manager.Handler(m, token))
	mux.Handle("/ui", ui.Handler())
	mux.Handle("/ui/", ui.Handler())
	server := &http.Server{Handler: mux, ReadHeaderTimeout: 5 * time.Second}
	go m.Run(ctx)
	go func() {
		<-ctx.Done()
		shutdown, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		_ = server.Shutdown(shutdown)
	}()
	err = server.Serve(listener)
	if errors.Is(err, http.ErrServerClosed) {
		return nil
	}
	return err
}

func request(ctx context.Context, dir, method, path string, payload any, output any) error {
	token, err := manager.Token(dir)
	if err != nil {
		return err
	}
	if err := ensureService(ctx, dir, token); err != nil {
		return err
	}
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
	client := &http.Client{Timeout: 10 * time.Second}
	resp, err := client.Do(req)
	if err != nil {
		return fmt.Errorf("service unavailable: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode >= 400 {
		message, _ := io.ReadAll(io.LimitReader(resp.Body, 4096))
		return errors.New(strings.TrimSpace(string(message)))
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

func usage() error {
	return errors.New(usageText)
}

const usageText = "usage: dxo add [-type file -o FILE [-parts N] [-sha256 HEX] | -type site [-dir DIR] [-playlist] | -type metalink [-dir DIR] [-parts N]] [-json] URL | batch [-dir DIR] [-parts N] [-json] FILE|- | ps [-a|--all] [-json] | inspect ID | pause ID | resume ID | cancel ID | ui | get -o FILE [-sha256 HEX] URL | site URL | serve | version"
