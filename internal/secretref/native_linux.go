//go:build linux

package secretref

import (
	"context"
	"fmt"
	"os"
	"strings"
	"time"

	"github.com/godbus/dbus/v5"
)

const (
	secretServiceName      = "org.freedesktop.secrets"
	secretServicePath      = dbus.ObjectPath("/org/freedesktop/secrets")
	secretServiceInterface = "org.freedesktop.Secret.Service"
	secretCollection       = "org.freedesktop.Secret.Collection"
	secretItem             = "org.freedesktop.Secret.Item"
	secretSession          = "org.freedesktop.Secret.Session"
	secretProps            = "org.freedesktop.DBus.Properties"
	secretCallTimeout      = 10 * time.Second
)

type secretValue struct {
	Session     dbus.ObjectPath
	Parameters  []byte
	Value       []byte
	ContentType string
}

type linuxSecretVault struct{}

func nativeVault() Vault { return linuxSecretVault{} }

// withSecretService requires an unlocked default collection. It never opens
// an interactive unlock prompt or creates an unprotected fallback.
func withSecretService(ctx context.Context, fn func(context.Context, *dbus.Conn, dbus.ObjectPath) error) error {
	ctx, cancel := context.WithTimeout(ctx, secretCallTimeout)
	defer cancel()
	address := os.Getenv("DBUS_SESSION_BUS_ADDRESS")
	if !strings.HasPrefix(address, "unix:") || strings.Contains(address, ";") {
		return ErrUnavailable
	}
	// Connect directly to the existing user bus. ConnectSessionBus would
	// autolaunch dbus-launch when the address is missing.
	conn, err := dbus.Connect(address)
	if err != nil {
		return ErrUnavailable
	}
	defer conn.Close()
	service := conn.Object(secretServiceName, secretServicePath)
	var collection dbus.ObjectPath
	if err := service.CallWithContext(ctx, secretServiceInterface+".ReadAlias", 0, "default").Store(&collection); err != nil || !collection.IsValid() || collection == "/" {
		return ErrUnavailable
	}
	var locked dbus.Variant
	if err := conn.Object(secretServiceName, collection).CallWithContext(ctx, secretProps+".Get", 0, secretCollection, "Locked").Store(&locked); err != nil {
		return ErrUnavailable
	}
	if isLocked, ok := locked.Value().(bool); !ok || isLocked {
		return ErrUnavailable
	}
	return fn(ctx, conn, collection)
}

func openSecretSession(ctx context.Context, conn *dbus.Conn) (dbus.ObjectPath, error) {
	var output dbus.Variant
	var session dbus.ObjectPath
	err := conn.Object(secretServiceName, secretServicePath).CallWithContext(ctx, secretServiceInterface+".OpenSession", 0, "plain", dbus.MakeVariant("")).Store(&output, &session)
	if err != nil || !session.IsValid() || session == "/" {
		return "", ErrUnavailable
	}
	return session, nil
}

func closeSecretSession(conn *dbus.Conn, session dbus.ObjectPath) {
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	_ = conn.Object(secretServiceName, session).CallWithContext(ctx, secretSession+".Close", 0).Err
}

func secretAttributes(ref Ref) map[string]string {
	return map[string]string{"service": serviceName, "account": string(ref)}
}

func (linuxSecretVault) Put(ctx context.Context, ref Ref, value []byte) error {
	if _, err := credentialTarget(ref); err != nil {
		return err
	}
	if len(value) == 0 {
		return ErrEmptySecret
	}
	return withSecretService(ctx, func(ctx context.Context, conn *dbus.Conn, collection dbus.ObjectPath) error {
		session, err := openSecretSession(ctx, conn)
		if err != nil {
			return err
		}
		defer closeSecretSession(conn, session)
		properties := map[string]dbus.Variant{
			secretItem + ".Label":      dbus.MakeVariant("Dexo download credential"),
			secretItem + ".Attributes": dbus.MakeVariant(secretAttributes(ref)),
		}
		secret := secretValue{Session: session, Parameters: []byte{}, Value: append([]byte(nil), value...), ContentType: "application/octet-stream"}
		defer clear(secret.Value)
		var item, prompt dbus.ObjectPath
		if err := conn.Object(secretServiceName, collection).CallWithContext(ctx, secretCollection+".CreateItem", 0, properties, secret, true).Store(&item, &prompt); err != nil {
			return fmt.Errorf("Secret Service create item: %w", err)
		}
		if prompt != "/" || !item.IsValid() || item == "/" {
			return ErrUnavailable
		}
		return nil
	})
}

func findSecretItem(ctx context.Context, conn *dbus.Conn, collection dbus.ObjectPath, ref Ref) (dbus.ObjectPath, error) {
	var items []dbus.ObjectPath
	err := conn.Object(secretServiceName, collection).CallWithContext(ctx, secretCollection+".SearchItems", 0, secretAttributes(ref)).Store(&items)
	if err != nil {
		return "", fmt.Errorf("Secret Service search: %w", err)
	}
	if len(items) == 0 {
		return "", ErrNotFound
	}
	if len(items) != 1 || !items[0].IsValid() || items[0] == "/" {
		return "", ErrUnavailable
	}
	return items[0], nil
}

func (linuxSecretVault) Get(ctx context.Context, ref Ref) ([]byte, error) {
	if _, err := credentialTarget(ref); err != nil {
		return nil, err
	}
	var result []byte
	err := withSecretService(ctx, func(ctx context.Context, conn *dbus.Conn, collection dbus.ObjectPath) error {
		item, err := findSecretItem(ctx, conn, collection, ref)
		if err != nil {
			return err
		}
		session, err := openSecretSession(ctx, conn)
		if err != nil {
			return err
		}
		defer closeSecretSession(conn, session)
		var secret secretValue
		if err := conn.Object(secretServiceName, item).CallWithContext(ctx, secretItem+".GetSecret", 0, session).Store(&secret); err != nil {
			return fmt.Errorf("Secret Service read item: %w", err)
		}
		result = append([]byte(nil), secret.Value...)
		clear(secret.Value)
		return nil
	})
	return result, err
}

func (linuxSecretVault) Delete(ctx context.Context, ref Ref) error {
	if _, err := credentialTarget(ref); err != nil {
		return err
	}
	return withSecretService(ctx, func(ctx context.Context, conn *dbus.Conn, collection dbus.ObjectPath) error {
		item, err := findSecretItem(ctx, conn, collection, ref)
		if err != nil {
			return err
		}
		var prompt dbus.ObjectPath
		if err := conn.Object(secretServiceName, item).CallWithContext(ctx, secretItem+".Delete", 0).Store(&prompt); err != nil {
			return fmt.Errorf("Secret Service delete item: %w", err)
		}
		if prompt != "/" {
			return ErrUnavailable
		}
		return nil
	})
}

var _ Vault = linuxSecretVault{}
