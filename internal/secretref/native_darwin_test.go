//go:build darwin

package secretref

import (
	"context"
	"errors"
	"os"
	"testing"
	"unsafe"
)

func TestMacScopedQueryUsesOnlyExplicitKeychain(t *testing.T) {
	const (
		keychain  = uintptr(11)
		searchKey = uintptr(12)
		uiKey     = uintptr(13)
		uiFail    = uintptr(14)
	)
	var arrayKeychain uintptr
	var gotKeys, gotValues []uintptr
	a := &keychainAPI{
		cfStringCreate: func(uintptr, string, uint32) uintptr { return 20 },
		cfArrayCreate: func(_ uintptr, values *uintptr, count int64, _ uintptr) uintptr {
			if count != 1 {
				t.Fatalf("keychain search list count = %d", count)
			}
			arrayKeychain = *values
			return 21
		},
		cfDictionaryCreate: func(_ uintptr, keys, values *uintptr, count int64, _, _ uintptr) uintptr {
			gotKeys = append([]uintptr(nil), unsafe.Slice(keys, int(count))...)
			gotValues = append([]uintptr(nil), unsafe.Slice(values, int(count))...)
			return 22
		},
		cfRelease:            func(uintptr) {},
		secClass:             1,
		genericPassword:      2,
		attrService:          3,
		attrAccount:          4,
		returnData:           5,
		booleanTrue:          6,
		matchSearchList:      searchKey,
		useAuthenticationUI:  uiKey,
		authenticationUIFail: uiFail,
	}
	d := macKeychainDriver{api: a, keychain: keychain}
	if _, err := d.query("temporary-account", true); err != nil {
		t.Fatal(err)
	}
	if arrayKeychain != keychain {
		t.Fatalf("query searched keychain %d, want %d", arrayKeychain, keychain)
	}
	if len(gotKeys) != 6 || gotKeys[4] != searchKey || gotValues[4] != 21 || gotKeys[5] != uiKey || gotValues[5] != uiFail {
		t.Fatalf("scoped query omitted keychain or authentication UI guard: keys %v, values %v", gotKeys, gotValues)
	}
}

func TestMacScopedReadFailsBeforeItemQueryWhenLocked(t *testing.T) {
	const keychain = uintptr(41)
	var copied bool
	d := macKeychainDriver{
		keychain: keychain,
		api: &keychainAPI{
			secKeychainGetStatus: func(got uintptr, status *uint32) int32 {
				if got != keychain {
					t.Fatalf("status checked keychain %d, want %d", got, keychain)
				}
				*status = 0
				return 0
			},
			secItemCopyMatching: func(uintptr, *uintptr) int32 { copied = true; return 0 },
		},
	}
	if _, err := d.read("temporary-account"); !errors.Is(err, ErrUnavailable) {
		t.Fatalf("locked read = %v, want ErrUnavailable", err)
	}
	if copied {
		t.Fatal("SecItemCopyMatching ran against a locked keychain")
	}
	if err := d.write("temporary-account", []byte("temporary-secret")); !errors.Is(err, ErrUnavailable) {
		t.Fatalf("locked write = %v, want ErrUnavailable", err)
	}
	if err := d.delete("temporary-account"); !errors.Is(err, ErrUnavailable) {
		t.Fatalf("locked delete = %v, want ErrUnavailable", err)
	}
}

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
