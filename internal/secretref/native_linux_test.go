//go:build !darwin && !windows

package secretref

import (
	"context"
	"errors"
	"testing"
)

func TestNativeStoreUnavailableWithoutBackend(t *testing.T) {
	store := NativeStore()
	if ref, err := store.Put(context.Background(), []byte("secret")); ref != "" || !errors.Is(err, ErrUnavailable) {
		t.Fatalf("native store fallback: %q, %v", ref, err)
	}
}
