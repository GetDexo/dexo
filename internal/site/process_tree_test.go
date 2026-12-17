package site

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"testing"
	"time"
)

const siteTestHelper = "DEXO_SITE_PROCESS_TREE_HELPER"

func TestMain(m *testing.M) {
	switch os.Getenv(siteTestHelper) {
	case "parent":
		child := exec.Command(os.Args[0])
		child.Env = append(os.Environ(), siteTestHelper+"=grandchild")
		child.Stdout, child.Stderr = os.Stdout, os.Stderr
		if err := child.Start(); err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(2)
		}
		fmt.Print("DEXO_PROGRESS\t10\t100\tnull\n")
		_ = child.Wait()
		os.Exit(0)
	case "grandchild":
		time.Sleep(2 * time.Second)
		_ = os.WriteFile(os.Getenv("DEXO_SITE_PROCESS_TREE_MARKER"), []byte("orphan"), 0600)
		os.Exit(0)
	}
	os.Exit(m.Run())
}

func TestSiteCancellationStopsExtractorChildren(t *testing.T) {
	current, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(current)
	if err != nil {
		t.Fatal(err)
	}
	bin := t.TempDir()
	name := "yt-dlp"
	if runtime.GOOS == "windows" {
		name += ".exe"
	}
	if err := os.WriteFile(filepath.Join(bin, name), data, 0700); err != nil {
		t.Fatal(err)
	}
	marker := filepath.Join(t.TempDir(), "orphaned-child")
	t.Setenv("PATH", bin)
	t.Setenv(siteTestHelper, "parent")
	t.Setenv("DEXO_SITE_PROCESS_TREE_MARKER", marker)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	var canceledAt time.Time
	_, err = RunWithResult(ctx, Config{
		URL: "https://example.com/watch", Dir: t.TempDir(),
		OnProgress: func(Progress) { canceledAt = time.Now(); cancel() },
	})
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("canceled site job returned %v", err)
	}
	if canceledAt.IsZero() {
		t.Fatal("extractor did not report progress before cancellation")
	}
	if elapsed := time.Since(canceledAt); elapsed > 1500*time.Millisecond {
		t.Fatalf("site cancellation left an extractor child holding stdout for %s", elapsed)
	}
	time.Sleep(2300 * time.Millisecond)
	if _, err := os.Stat(marker); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("orphaned extractor child wrote after cancellation: %v", err)
	}
}
