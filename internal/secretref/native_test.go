package secretref

import (
	"bytes"
	"context"
	"errors"
	"strings"
	"testing"
)

type recordingDriver struct {
	target string
	secret []byte
	err    error
}

func (d *recordingDriver) write(target string, secret []byte) error {
	d.target = target
	if d.err != nil {
		return d.err
	}
	d.secret = append([]byte(nil), secret...)
	return nil
}
func (d *recordingDriver) read(target string) ([]byte, error) {
	d.target = target
	if d.err != nil {
		return nil, d.err
	}
	return append([]byte(nil), d.secret...), nil
}
func (d *recordingDriver) delete(target string) error {
	d.target = target
	if d.err == nil {
		d.secret = nil
	}
	return d.err
}

func TestNativeVaultUsesNamespacedOpaqueTarget(t *testing.T) {
	ctx := context.Background()
	driver := new(recordingDriver)
	store := NewStore(credentialVault{driver: driver})
	ref, err := store.Put(ctx, []byte("private-password"))
	if err != nil {
		t.Fatal(err)
	}
	if driver.target != serviceName+"/"+string(ref) || strings.Contains(driver.target, "private-password") {
		t.Fatalf("unsafe credential target %q", driver.target)
	}
	got, err := store.Get(ctx, ref)
	if err != nil || !bytes.Equal(got, []byte("private-password")) {
		t.Fatalf("read %q, %v", got, err)
	}
	if err := store.Delete(ctx, ref); err != nil || driver.secret != nil {
		t.Fatalf("delete: %v", err)
	}
}

func TestNativeVaultFailsClosed(t *testing.T) {
	ctx := context.Background()
	ref, err := NewRef()
	if err != nil {
		t.Fatal(err)
	}
	vault := credentialVault{}
	if err := vault.Put(ctx, ref, []byte("secret")); !errors.Is(err, ErrUnavailable) {
		t.Fatalf("nil driver write: %v", err)
	}
	if _, err := vault.Get(ctx, ref); !errors.Is(err, ErrUnavailable) {
		t.Fatalf("nil driver read: %v", err)
	}
	if err := vault.Delete(ctx, ref); !errors.Is(err, ErrUnavailable) {
		t.Fatalf("nil driver delete: %v", err)
	}
	if err := vault.Put(ctx, Ref("secret"), []byte("secret")); !errors.Is(err, ErrInvalidRef) {
		t.Fatalf("invalid ref reached driver: %v", err)
	}
	driver := &recordingDriver{err: ErrNotFound}
	store := NewStore(credentialVault{driver: driver})
	if _, err := store.Get(ctx, ref); !errors.Is(err, ErrNotFound) {
		t.Fatalf("missing credential: %v", err)
	}
	if err := store.Delete(ctx, ref); !errors.Is(err, ErrNotFound) {
		t.Fatalf("missing credential delete: %v", err)
	}
}
