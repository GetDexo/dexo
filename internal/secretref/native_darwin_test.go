//go:build darwin

package secretref

import (
	"context"
	"errors"
	"os"
	"testing"
)

// Set DEXO_TEST_NATIVE_VAULT=1 on a macOS desktop to exercise the user's
// Keychain. The random account is deleted before the test returns.
func TestMacKeychainRoundTrip(t *testing.T) {
	if os.Getenv("DEXO_TEST_NATIVE_VAULT") != "1" {
		t.Skip("set DEXO_TEST_NATIVE_VAULT=1 for a live macOS Keychain test")
	}
	ctx := context.Background()
	store := NativeStore()
	ref, err := store.Put(ctx, []byte("dexo-keychain-test-1"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := store.Delete(ctx, ref); err != nil && !errors.Is(err, ErrNotFound) {
			t.Errorf("cleanup Keychain item: %v", err)
		}
	})
	got, err := store.Get(ctx, ref)
	if err != nil || string(got) != "dexo-keychain-test-1" {
		t.Fatalf("read Keychain item: %v", err)
	}
	if err := store.vault.Put(ctx, ref, []byte("dexo-keychain-test-2")); err != nil {
		t.Fatalf("update Keychain item: %v", err)
	}
	got, err = store.Get(ctx, ref)
	if err != nil || string(got) != "dexo-keychain-test-2" {
		t.Fatalf("read updated Keychain item: %v", err)
	}
	if err := store.Delete(ctx, ref); err != nil {
		t.Fatalf("delete Keychain item: %v", err)
	}
	if _, err := store.Get(ctx, ref); !errors.Is(err, ErrNotFound) {
		t.Fatalf("missing Keychain item: %v", err)
	}
}
