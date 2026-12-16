// Package updatecheck performs a read-only check for public Dexo releases.
package updatecheck

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"regexp"
	"strconv"
	"strings"
	"time"
)

const latestAPI = "https://api.github.com/repos/GetDexo/dexo/releases/latest"
const maxResponseBytes = 1 << 20
const checkTimeout = 5 * time.Second

var versionPattern = regexp.MustCompile(`^v?(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)(-([0-9A-Za-z-]+(\.[0-9A-Za-z-]+)*))?(\+([0-9A-Za-z-]+(\.[0-9A-Za-z-]+)*))?$`)

type version struct {
	numbers [3]uint64
	pre     []string
}

func parseVersion(raw string) (version, error) {
	var result version
	if len(raw) > 128 {
		return result, errors.New("invalid semantic version")
	}
	parts := versionPattern.FindStringSubmatch(raw)
	if parts == nil {
		return result, errors.New("invalid semantic version")
	}
	for i := range result.numbers {
		n, err := strconv.ParseUint(parts[i+1], 10, 64)
		if err != nil {
			return version{}, errors.New("invalid semantic version")
		}
		result.numbers[i] = n
	}
	if parts[5] != "" {
		result.pre = strings.Split(parts[5], ".")
		for _, id := range result.pre {
			if len(id) > 1 && id[0] == '0' && numeric(id) {
				return version{}, errors.New("invalid semantic version")
			}
		}
	}
	return result, nil
}

// ValidReleaseVersion accepts only a bounded semantic release tag.
func ValidReleaseVersion(raw string) bool {
	_, err := parseVersion(raw)
	return err == nil
}

func numeric(value string) bool {
	for _, b := range []byte(value) {
		if b < '0' || b > '9' {
			return false
		}
	}
	return true
}

func compare(a, b version) int {
	for i := range a.numbers {
		if a.numbers[i] < b.numbers[i] {
			return -1
		}
		if a.numbers[i] > b.numbers[i] {
			return 1
		}
	}
	if len(a.pre) == 0 && len(b.pre) > 0 {
		return 1
	}
	if len(a.pre) > 0 && len(b.pre) == 0 {
		return -1
	}
	for i := 0; i < min(len(a.pre), len(b.pre)); i++ {
		x, y := a.pre[i], b.pre[i]
		if x == y {
			continue
		}
		xNum, yNum := numeric(x), numeric(y)
		if xNum && !yNum {
			return -1
		}
		if !xNum && yNum {
			return 1
		}
		if xNum && yNum {
			if len(x) < len(y) {
				return -1
			}
			if len(x) > len(y) {
				return 1
			}
		}
		if x < y {
			return -1
		}
		return 1
	}
	if len(a.pre) < len(b.pre) {
		return -1
	}
	if len(a.pre) > len(b.pre) {
		return 1
	}
	return 0
}

// Result never contains executable code, downloaded assets, or a mutable URL
// from a release response. UpdateAvailable is nil for an unversioned build.
type Result struct {
	CurrentVersion  string `json:"current_version"`
	LatestVersion   string `json:"latest_version"`
	Status          string `json:"status"`
	UpdateAvailable *bool  `json:"update_available"`
	ReleaseURL      string `json:"release_url"`
}

// Check uses a fixed HTTPS GitHub API endpoint and does not follow redirects.
// DEXO_GITHUB_TOKEN is optional for environments sharing a rate-limited IP,
// such as hosted CI runners. It is sent only to that fixed API endpoint.
func Check(ctx context.Context, current string) (Result, error) {
	return checkWithToken(ctx, current, releaseClient(nil), os.Getenv("DEXO_GITHUB_TOKEN"))
}

func releaseClient(transport http.RoundTripper) *http.Client {
	return &http.Client{
		Timeout:       checkTimeout,
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
		Transport:     transport,
	}
}

func check(ctx context.Context, current string, client *http.Client) (Result, error) {
	return checkWithToken(ctx, current, client, "")
}

func checkWithToken(ctx context.Context, current string, client *http.Client, token string) (Result, error) {
	ctx, cancel := context.WithTimeout(ctx, checkTimeout)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, latestAPI, nil)
	if err != nil {
		return Result{}, err
	}
	req.Header.Set("Accept", "application/vnd.github+json")
	req.Header.Set("X-GitHub-Api-Version", "2022-11-28")
	req.Header.Set("User-Agent", "Dexo-update-check")
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	resp, err := client.Do(req)
	if err != nil {
		return Result{}, fmt.Errorf("check GitHub releases: %w", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode == http.StatusNotFound {
		return Result{}, errors.New("no public Dexo release found")
	}
	if resp.StatusCode != http.StatusOK {
		return Result{}, fmt.Errorf("GitHub releases returned HTTP %d", resp.StatusCode)
	}
	data, err := io.ReadAll(io.LimitReader(resp.Body, maxResponseBytes+1))
	if err != nil {
		return Result{}, fmt.Errorf("read GitHub release: %w", err)
	}
	if len(data) > maxResponseBytes {
		return Result{}, errors.New("GitHub release response too large")
	}
	var release struct {
		Tag        string `json:"tag_name"`
		Draft      bool   `json:"draft"`
		Prerelease bool   `json:"prerelease"`
	}
	if json.Unmarshal(data, &release) != nil {
		return Result{}, errors.New("invalid GitHub release response")
	}
	latest, err := parseVersion(release.Tag)
	if err != nil || release.Draft || release.Prerelease {
		return Result{}, errors.New("GitHub returned an invalid public release")
	}
	result := Result{CurrentVersion: current, LatestVersion: release.Tag, ReleaseURL: "https://github.com/GetDexo/dexo/releases/tag/" + url.PathEscape(release.Tag)}
	installed, err := parseVersion(current)
	if err != nil {
		result.Status = "unknown"
		return result, nil
	}
	newer := compare(installed, latest) < 0
	result.UpdateAvailable = &newer
	switch {
	case newer:
		result.Status = "update_available"
	case compare(installed, latest) > 0:
		result.Status = "ahead"
	default:
		result.Status = "up_to_date"
	}
	return result, nil
}
