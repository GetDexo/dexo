//go:build windows

package secretref

import (
	"context"
	"errors"
	"os"
	"testing"
)

func TestWindowsDriverRejectsOversizeWithoutVaultWrite(t *testing.T) {
	if err := (windowsDriver{}).write("net.getdexo.credentials/test", make([]byte, 2561)); !errors.Is(err, ErrTooLarge) {
		t.Fatalf("oversize secret: %v", err)
	}
}

// Set DEXO_TEST_NATIVE_VAULT=1 on a Windows desktop to exercise the actual
// Credential Manager. The random target is removed before the test returns.
func TestWindowsCredentialManagerRoundTrip(t *testing.T) {
	if os.Getenv("DEXO_TEST_NATIVE_VAULT") != "1" {
		t.Skip("set DEXO_TEST_NATIVE_VAULT=1 for a live Windows vault test")
	}
	store := NativeStore()
	ref, err := store.Put(context.Background(), []byte("dexo-native-vault-round-trip"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := store.Delete(context.Background(), ref); err != nil {
			t.Errorf("cleanup credential: %v", err)
		}
	})
	got, err := store.Get(context.Background(), ref)
	if err != nil || string(got) != "dexo-native-vault-round-trip" {
		t.Fatalf("read credential: %v", err)
	}
}
