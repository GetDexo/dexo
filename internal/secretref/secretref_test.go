package secretref

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"
)

type memoryVault struct{ values map[Ref][]byte }

func (m *memoryVault) Put(_ context.Context, ref Ref, secret []byte) error {
	if m.values == nil {
		m.values = make(map[Ref][]byte)
	}
	m.values[ref] = append([]byte(nil), secret...)
	return nil
}
func (m *memoryVault) Get(_ context.Context, ref Ref) ([]byte, error) {
	value, ok := m.values[ref]
	if !ok {
		return nil, errors.New("not found")
	}
	return append([]byte(nil), value...), nil
}
func (m *memoryVault) Delete(_ context.Context, ref Ref) error {
	delete(m.values, ref)
	return nil
}

type failingVault struct{ memoryVault }

func (*failingVault) Put(context.Context, Ref, []byte) error { return ErrUnavailable }

func TestStorePersistsOnlyOpaqueReference(t *testing.T) {
	vault := new(memoryVault)
	store := NewStore(vault)
	secret := []byte("private-password")
	ref, err := store.Put(context.Background(), secret)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := Parse(string(ref)); err != nil {
		t.Fatalf("generated ref is invalid: %v", err)
	}
	encoded, err := json.Marshal(struct {
		Credential Ref `json:"credential_ref"`
	}{ref})
	if err != nil || strings.Contains(string(encoded), string(secret)) {
		t.Fatalf("job-shaped record includes secret: %s, %v", encoded, err)
	}
	secret[0] = 'X'
	got, err := store.Get(context.Background(), ref)
	if err != nil || string(got) != "private-password" {
		t.Fatalf("vault returned %q: %v", got, err)
	}
	if err := store.Delete(context.Background(), ref); err != nil || len(vault.values) != 0 {
		t.Fatalf("delete failed: %v", err)
	}
}

func TestStoreFailsClosed(t *testing.T) {
	ctx := context.Background()
	ref, err := NewRef()
	if err != nil {
		t.Fatal(err)
	}
	for _, store := range []*Store{nil, NewStore(nil)} {
		if got, err := store.Put(ctx, []byte("password")); got != "" || !errors.Is(err, ErrUnavailable) {
			t.Fatalf("Put with no vault: %q, %v", got, err)
		}
		if _, err := store.Get(ctx, ref); !errors.Is(err, ErrUnavailable) {
			t.Fatalf("Get with no vault: %v", err)
		}
	}
	if got, err := NewStore(new(failingVault)).Put(ctx, []byte("password")); got != "" || !errors.Is(err, ErrUnavailable) {
		t.Fatalf("failed native write exposed ref: %q, %v", got, err)
	}
	if got, err := NewStore(new(memoryVault)).Put(ctx, nil); got != "" || !errors.Is(err, ErrEmptySecret) {
		t.Fatalf("empty secret: %q, %v", got, err)
	}
}

func TestParseRejectsNoncanonicalAndCredentialText(t *testing.T) {
	for _, raw := range []string{"", "password", "dexo-secret:v2:abc", "dexo-secret:v1:abc", "dexo-secret:v1:" + strings.Repeat("A", 42) + "B", "dexo-secret:v1:" + strings.Repeat("/", 43)} {
		if _, err := Parse(raw); !errors.Is(err, ErrInvalidRef) {
			t.Fatalf("accepted %q: %v", raw, err)
		}
	}
}
