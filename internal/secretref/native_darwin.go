//go:build darwin

package secretref

import (
	"errors"
	"fmt"
	"runtime"
	"sync"
	"unsafe"

	"github.com/ebitengine/purego"
)

const (
	securityFramework       = "/System/Library/Frameworks/Security.framework/Security"
	coreFoundationFramework = "/System/Library/Frameworks/CoreFoundation.framework/CoreFoundation"
	cfStringEncodingUTF8    = 0x08000100
	errSecItemNotFound      = -25300
	errSecDuplicateItem     = -25299
)

type keychainAPI struct {
	cfStringCreate      func(uintptr, string, uint32) uintptr
	cfDataCreate        func(uintptr, *byte, int64) uintptr
	cfDataLength        func(uintptr) int64
	cfDataBytes         func(uintptr) uintptr
	cfDictionaryCreate  func(uintptr, *uintptr, *uintptr, int64, uintptr, uintptr) uintptr
	cfRelease           func(uintptr)
	copyMemory          func(unsafe.Pointer, uintptr, uintptr) uintptr
	secItemAdd          func(uintptr, uintptr) int32
	secItemUpdate       func(uintptr, uintptr) int32
	secItemCopyMatching func(uintptr, *uintptr) int32
	secItemDelete       func(uintptr) int32
	keyCallbacks        uintptr
	valueCallbacks      uintptr
	secClass            uintptr
	genericPassword     uintptr
	attrService         uintptr
	attrAccount         uintptr
	valueData           uintptr
	returnData          uintptr
	booleanTrue         uintptr
}

var keychainLoader struct {
	sync.Once
	api *keychainAPI
	err error
}

func nativeVault() Vault {
	keychainLoader.Do(func() { keychainLoader.api, keychainLoader.err = loadKeychainAPI() })
	if keychainLoader.err != nil {
		return nil
	}
	return credentialVault{driver: macKeychainDriver{keychainLoader.api}}
}

type macKeychainDriver struct{ api *keychainAPI }

func loadKeychainAPI() (*keychainAPI, error) {
	cf, err := purego.Dlopen(coreFoundationFramework, purego.RTLD_NOW|purego.RTLD_LOCAL)
	if err != nil {
		return nil, fmt.Errorf("load CoreFoundation: %w", err)
	}
	sec, err := purego.Dlopen(securityFramework, purego.RTLD_NOW|purego.RTLD_LOCAL)
	if err != nil {
		return nil, fmt.Errorf("load Security: %w", err)
	}
	libSystem, err := purego.Dlopen("/usr/lib/libSystem.B.dylib", purego.RTLD_NOW|purego.RTLD_LOCAL)
	if err != nil {
		return nil, fmt.Errorf("load libSystem: %w", err)
	}
	a := new(keychainAPI)
	functions := []struct {
		handle uintptr
		name   string
		fn     any
	}{
		{cf, "CFStringCreateWithCString", &a.cfStringCreate},
		{cf, "CFDataCreate", &a.cfDataCreate},
		{cf, "CFDataGetLength", &a.cfDataLength},
		{cf, "CFDataGetBytePtr", &a.cfDataBytes},
		{cf, "CFDictionaryCreate", &a.cfDictionaryCreate},
		{cf, "CFRelease", &a.cfRelease},
		{libSystem, "memcpy", &a.copyMemory},
		{sec, "SecItemAdd", &a.secItemAdd},
		{sec, "SecItemUpdate", &a.secItemUpdate},
		{sec, "SecItemCopyMatching", &a.secItemCopyMatching},
		{sec, "SecItemDelete", &a.secItemDelete},
	}
	for _, function := range functions {
		sym, err := purego.Dlsym(function.handle, function.name)
		if err != nil {
			return nil, fmt.Errorf("load %s: %w", function.name, err)
		}
		purego.RegisterFunc(function.fn, sym)
	}
	globals := []struct {
		handle uintptr
		name   string
		value  *uintptr
		direct bool
	}{
		{cf, "kCFTypeDictionaryKeyCallBacks", &a.keyCallbacks, true},
		{cf, "kCFTypeDictionaryValueCallBacks", &a.valueCallbacks, true},
		{cf, "kCFBooleanTrue", &a.booleanTrue, false},
		{sec, "kSecClass", &a.secClass, false},
		{sec, "kSecClassGenericPassword", &a.genericPassword, false},
		{sec, "kSecAttrService", &a.attrService, false},
		{sec, "kSecAttrAccount", &a.attrAccount, false},
		{sec, "kSecValueData", &a.valueData, false},
		{sec, "kSecReturnData", &a.returnData, false},
	}
	for _, global := range globals {
		sym, err := purego.Dlsym(global.handle, global.name)
		if err != nil {
			return nil, fmt.Errorf("load %s: %w", global.name, err)
		}
		if global.direct {
			*global.value = sym
		} else {
			a.copyMemory(unsafe.Pointer(global.value), sym, unsafe.Sizeof(uintptr(0)))
		}
		if *global.value == 0 {
			return nil, fmt.Errorf("load %s: null symbol", global.name)
		}
	}
	return a, nil
}

func (a *keychainAPI) stringValue(s string) (uintptr, error) {
	if len(s) == 0 {
		return 0, errors.New("empty keychain attribute")
	}
	value := a.cfStringCreate(0, s, cfStringEncodingUTF8)
	if value == 0 {
		return 0, ErrUnavailable
	}
	return value, nil
}

func (a *keychainAPI) dictionary(keys, values []uintptr) (uintptr, error) {
	if len(keys) == 0 || len(keys) != len(values) {
		return 0, errors.New("invalid keychain dictionary")
	}
	dict := a.cfDictionaryCreate(0, &keys[0], &values[0], int64(len(keys)), a.keyCallbacks, a.valueCallbacks)
	runtime.KeepAlive(keys)
	runtime.KeepAlive(values)
	if dict == 0 {
		return 0, ErrUnavailable
	}
	return dict, nil
}

func (a *keychainAPI) query(target string, returnData bool) (uintptr, error) {
	service, err := a.stringValue(serviceName)
	if err != nil {
		return 0, err
	}
	defer a.cfRelease(service)
	account, err := a.stringValue(target)
	if err != nil {
		return 0, err
	}
	defer a.cfRelease(account)
	keys := []uintptr{a.secClass, a.attrService, a.attrAccount}
	values := []uintptr{a.genericPassword, service, account}
	if returnData {
		keys = append(keys, a.returnData)
		values = append(values, a.booleanTrue)
	}
	return a.dictionary(keys, values)
}

func (a *keychainAPI) data(secret []byte) (uintptr, error) {
	if len(secret) == 0 {
		return 0, ErrEmptySecret
	}
	value := a.cfDataCreate(0, &secret[0], int64(len(secret)))
	runtime.KeepAlive(secret)
	if value == 0 {
		return 0, ErrUnavailable
	}
	return value, nil
}

func keychainStatus(operation string, status int32) error {
	if status == 0 {
		return nil
	}
	if status == errSecItemNotFound {
		return ErrNotFound
	}
	return fmt.Errorf("macOS Keychain %s failed (OSStatus %d)", operation, status)
}

func (d macKeychainDriver) write(target string, secret []byte) error {
	a := d.api
	query, err := a.query(target, false)
	if err != nil {
		return err
	}
	defer a.cfRelease(query)
	data, err := a.data(secret)
	if err != nil {
		return err
	}
	defer a.cfRelease(data)
	service, err := a.stringValue(serviceName)
	if err != nil {
		return err
	}
	defer a.cfRelease(service)
	account, err := a.stringValue(target)
	if err != nil {
		return err
	}
	defer a.cfRelease(account)
	attributes, err := a.dictionary(
		[]uintptr{a.secClass, a.attrService, a.attrAccount, a.valueData},
		[]uintptr{a.genericPassword, service, account, data},
	)
	if err != nil {
		return err
	}
	defer a.cfRelease(attributes)
	status := a.secItemAdd(attributes, 0)
	if status == errSecDuplicateItem {
		update, err := a.dictionary([]uintptr{a.valueData}, []uintptr{data})
		if err != nil {
			return err
		}
		defer a.cfRelease(update)
		status = a.secItemUpdate(query, update)
	}
	return keychainStatus("write", status)
}

func (d macKeychainDriver) read(target string) ([]byte, error) {
	a := d.api
	query, err := a.query(target, true)
	if err != nil {
		return nil, err
	}
	defer a.cfRelease(query)
	var result uintptr
	status := a.secItemCopyMatching(query, &result)
	if err := keychainStatus("read", status); err != nil {
		return nil, err
	}
	if result == 0 {
		return nil, ErrUnavailable
	}
	defer a.cfRelease(result)
	length := a.cfDataLength(result)
	if length < 0 || length > 1<<20 {
		return nil, ErrTooLarge
	}
	if length == 0 {
		return []byte{}, nil
	}
	ptr := a.cfDataBytes(result)
	if ptr == 0 {
		return nil, ErrUnavailable
	}
	secret := make([]byte, int(length))
	a.copyMemory(unsafe.Pointer(&secret[0]), ptr, uintptr(length))
	return secret, nil
}

func (d macKeychainDriver) delete(target string) error {
	query, err := d.api.query(target, false)
	if err != nil {
		return err
	}
	defer d.api.cfRelease(query)
	return keychainStatus("delete", d.api.secItemDelete(query))
}
