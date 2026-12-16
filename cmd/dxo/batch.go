package main

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"net/url"
	"os"
	"path"
	"path/filepath"
	"strings"
	"unicode"

	"github.com/GetDexo/dexo/internal/batch"
	"github.com/GetDexo/dexo/internal/manager"
)

func runBatch(ctx context.Context, stateDir string, args []string) error {
	f := flag.NewFlagSet("batch", flag.ContinueOnError)
	dir := f.String("dir", ".", "existing destination directory")
	parts := f.Int("parts", 4, "maximum HTTP connections per job")
	category := f.String("category", "", "optional category label for every job")
	notBefore := f.String("not-before", "", "start jobs after this RFC3339 time")
	jsonOutput := f.Bool("json", false, "print one JSON job per line")
	if err := f.Parse(args); err != nil {
		return err
	}
	if f.NArg() != 1 {
		return usage()
	}
	if *parts < 1 || *parts > 32 {
		return errors.New("parts must be between 1 and 32")
	}
	absoluteDir, err := filepath.Abs(*dir)
	if err != nil {
		return err
	}
	info, err := os.Stat(absoluteDir)
	if err != nil || !info.IsDir() {
		return errors.New("batch destination directory does not exist")
	}
	input := os.Stdin
	if f.Arg(0) != "-" {
		input, err = os.Open(f.Arg(0))
		if err != nil {
			return err
		}
		defer input.Close()
	}
	urls, err := batch.Parse(input, batch.Limits{})
	if err != nil {
		return err
	}
	outputs := make([]string, len(urls))
	for i, raw := range urls {
		outputs[i] = filepath.Join(absoluteDir, batchFilename(i+1, raw))
		if _, err := os.Stat(outputs[i]); err == nil {
			return fmt.Errorf("batch destination already exists: %s", outputs[i])
		} else if !errors.Is(err, os.ErrNotExist) {
			return err
		}
	}
	for i, raw := range urls {
		payload := map[string]any{"type": "file", "url": raw, "output": outputs[i], "parts": *parts}
		if *category != "" {
			payload["category"] = *category
		}
		if *notBefore != "" {
			payload["not_before"] = *notBefore
		}
		var job manager.Job
		if err := request(ctx, stateDir, "POST", "/v1/jobs", payload, &job); err != nil {
			return fmt.Errorf("queued %d of %d jobs; item %d: %w", i, len(urls), i+1, err)
		}
		if *jsonOutput {
			if err := json.NewEncoder(os.Stdout).Encode(job); err != nil {
				return err
			}
		} else {
			fmt.Printf("%s\t%s\t%s\n", job.ID, job.State, job.Output)
		}
	}
	return nil
}

func batchFilename(index int, raw string) string {
	u, _ := url.Parse(raw) // batch.Parse validates every URL before this call.
	base := path.Base(u.Path)
	if base == "." || base == "/" || base == "" {
		base = "download"
	}
	var safe strings.Builder
	for _, r := range base {
		if unicode.IsControl(r) || strings.ContainsRune("<>:\"/\\|?*", r) {
			safe.WriteRune('_')
		} else {
			safe.WriteRune(r)
		}
	}
	base = strings.Trim(safe.String(), " .")
	if base == "" {
		base = "download"
	}
	if len(base) > 120 {
		base = string([]rune(base)[:min(len([]rune(base)), 60)])
	}
	return fmt.Sprintf("%04d-%s", index, base)
}
