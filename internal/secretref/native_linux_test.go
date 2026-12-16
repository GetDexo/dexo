//go:build linux

package secretref

import (
	"bytes"
	"context"
	"errors"
	"os"
	"testing"
)

func TestLinuxVaultFailsWithoutSessionBus(t *testing.T) {
	for _, address := range []string{"", "unix:path=/nonexistent/dexo-test-session-bus", "tcp:host=example.com,port=1234", "unix:path=/tmp/local;tcp:host=example.com,port=1234"} {
		t.Setenv("DBUS_SESSION_BUS_ADDRESS", address)
		store := NativeStore()
		if ref, err := store.Put(context.Background(), []byte("secret")); ref != "" || !errors.Is(err, ErrUnavailable) {
			t.Fatalf("address %q caused fallback: %q, %v", address, ref, err)
		}
	}
}

func TestLinuxSecretServiceRoundTrip(t *testing.T) {
	if os.Getenv("DEXO_TEST_NATIVE_VAULT") != "1" {
		t.Skip("set DEXO_TEST_NATIVE_VAULT=1 with an unlocked Secret Service")
	}
	ctx := context.Background()
	store := NativeStore()
	first := []byte("dexo-linux-vault-test\x00first")
	ref, err := store.Put(ctx, first)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := store.Delete(ctx, ref); err != nil && !errors.Is(err, ErrNotFound) {
			t.Errorf("cleanup Secret Service item: %v", err)
		}
	})
	got, err := store.Get(ctx, ref)
	if err != nil || !bytes.Equal(got, first) {
		t.Fatalf("read Secret Service item: %v", err)
	}
	second := []byte("dexo-linux-vault-test-second")
	if err := store.vault.Put(ctx, ref, second); err != nil {
		t.Fatalf("replace Secret Service item: %v", err)
	}
	got, err = store.Get(ctx, ref)
	if err != nil || !bytes.Equal(got, second) {
		t.Fatalf("read replaced Secret Service item: %v", err)
	}
	if err := store.Delete(ctx, ref); err != nil {
		t.Fatalf("delete Secret Service item: %v", err)
	}
	if _, err := store.Get(ctx, ref); !errors.Is(err, ErrNotFound) {
		t.Fatalf("missing Secret Service item: %v", err)
	}
}
