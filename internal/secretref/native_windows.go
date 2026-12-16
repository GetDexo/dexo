//go:build windows

package secretref

import (
	"errors"

	"github.com/danieljoos/wincred"
)

type windowsDriver struct{}

func nativeVault() Vault { return credentialVault{driver: windowsDriver{}} }

func (windowsDriver) write(target string, secret []byte) error {
	// Windows Credential Manager permits at most 2,560 bytes per credential.
	if len(secret) > 2560 {
		return ErrTooLarge
	}
	credential := wincred.NewGenericCredential(target)
	credential.CredentialBlob = append([]byte(nil), secret...)
	defer clear(credential.CredentialBlob)
	return credential.Write()
}

func (windowsDriver) read(target string) ([]byte, error) {
	credential, err := wincred.GetGenericCredential(target)
	if errors.Is(err, wincred.ErrElementNotFound) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	secret := append([]byte(nil), credential.CredentialBlob...)
	clear(credential.CredentialBlob)
	return secret, nil
}

func (windowsDriver) delete(target string) error {
	credential := wincred.NewGenericCredential(target)
	if err := credential.Delete(); err != nil {
		if errors.Is(err, wincred.ErrElementNotFound) {
			return ErrNotFound
		}
		return err
	}
	return nil
}
