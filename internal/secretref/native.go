package secretref

import (
	"context"
	"fmt"
)

const serviceName = "net.getdexo.credentials"

type credentialDriver interface {
	write(string, []byte) error
	read(string) ([]byte, error)
	delete(string) error
}

type credentialVault struct{ driver credentialDriver }

func nativeVault() Vault {
	if driver := systemDriver(); driver != nil {
		return credentialVault{driver: driver}
	}
	return nil
}

func credentialTarget(ref Ref) (string, error) {
	if _, err := Parse(string(ref)); err != nil {
		return "", err
	}
	return serviceName + "/" + string(ref), nil
}

func (v credentialVault) Put(ctx context.Context, ref Ref, secret []byte) error {
	target, err := credentialTarget(ref)
	if err != nil {
		return err
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	if v.driver == nil {
		return ErrUnavailable
	}
	if err := v.driver.write(target, secret); err != nil {
		return fmt.Errorf("native vault write: %w", err)
	}
	return nil
}

func (v credentialVault) Get(ctx context.Context, ref Ref) ([]byte, error) {
	target, err := credentialTarget(ref)
	if err != nil {
		return nil, err
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if v.driver == nil {
		return nil, ErrUnavailable
	}
	secret, err := v.driver.read(target)
	if err != nil {
		return nil, fmt.Errorf("native vault read: %w", err)
	}
	return secret, nil
}

func (v credentialVault) Delete(ctx context.Context, ref Ref) error {
	target, err := credentialTarget(ref)
	if err != nil {
		return err
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	if v.driver == nil {
		return ErrUnavailable
	}
	if err := v.driver.delete(target); err != nil {
		return fmt.Errorf("native vault delete: %w", err)
	}
	return nil
}
