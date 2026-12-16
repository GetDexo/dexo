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
	keychainUnlocked        = 1 // kSecUnlockStateStatus from SecKeychain.h
)

type keychainAPI struct {
	cfStringCreate       func(uintptr, string, uint32) uintptr
	cfDataCreate         func(uintptr, *byte, int64) uintptr
	cfDataLength         func(uintptr) int64
	cfDataBytes          func(uintptr) uintptr
	cfDictionaryCreate   func(uintptr, *uintptr, *uintptr, int64, uintptr, uintptr) uintptr
	cfArrayCreate        func(uintptr, *uintptr, int64, uintptr) uintptr
	cfRelease            func(uintptr)
	copyMemory           func(unsafe.Pointer, uintptr, uintptr) uintptr
	secItemAdd           func(uintptr, uintptr) int32
	secItemUpdate        func(uintptr, uintptr) int32
	secItemCopyMatching  func(uintptr, *uintptr) int32
	secItemDelete        func(uintptr) int32
	secKeychainCreate    func(*byte, uint32, *byte, bool, uintptr, *uintptr) int32
	secKeychainOpen      func(*byte, *uintptr) int32
	secKeychainLock      func(uintptr) int32
	secKeychainUnlock    func(uintptr, uint32, *byte, bool) int32
	secKeychainGetStatus func(uintptr, *uint32) int32
	keyCallbacks         uintptr
	valueCallbacks       uintptr
	arrayCallbacks       uintptr
	secClass             uintptr
	genericPassword      uintptr
	attrService          uintptr
	attrAccount          uintptr
	valueData            uintptr
	returnData           uintptr
	useKeychain          uintptr
	matchSearchList      uintptr
	useAuthenticationUI  uintptr
	authenticationUIFail uintptr
	booleanTrue          uintptr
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
	return credentialVault{driver: macKeychainDriver{api: keychainLoader.api}}
}

type macKeychainDriver struct {
	api      *keychainAPI
	keychain uintptr // nil uses the normal user keychain; non-nil is explicitly scoped.
}

// OpenMacKeychainStore uses one existing file-based keychain without changing
// the user's default keychain or search list. The caller owns the keychain file.
func OpenMacKeychainStore(path string) (*Store, error) {
	if path == "" {
		return nil, errors.New("empty keychain path")
	}
	keychainLoader.Do(func() { keychainLoader.api, keychainLoader.err = loadKeychainAPI() })
	if keychainLoader.err != nil {
		return nil, keychainLoader.err
	}
	var ref uintptr
	pathBytes := append([]byte(path), 0)
	if err := keychainStatus("open", keychainLoader.api.secKeychainOpen(&pathBytes[0], &ref)); err != nil {
		return nil, err
	}
	if ref == 0 {
		return nil, ErrUnavailable
	}
	driver := &macKeychainDriver{api: keychainLoader.api, keychain: ref}
	runtime.SetFinalizer(driver, func(d *macKeychainDriver) { d.api.cfRelease(d.keychain) })
	return NewStore(credentialVault{driver: driver}), nil
}

// CreateMacKeychainStore creates a private file-based keychain for an explicit
// caller-owned path. It does not change the default keychain or search list,
// and never requests UI interaction. The caller must remove the file.
func CreateMacKeychainStore(path string, password []byte) (*Store, error) {
	if path == "" || len(password) == 0 {
		return nil, errors.New("keychain path and password are required")
	}
	keychainLoader.Do(func() { keychainLoader.api, keychainLoader.err = loadKeychainAPI() })
	if keychainLoader.err != nil {
		return nil, keychainLoader.err
	}
	var ref uintptr
	pathBytes := append([]byte(path), 0)
	status := keychainLoader.api.secKeychainCreate(&pathBytes[0], uint32(len(password)), &password[0], false, 0, &ref)
	runtime.KeepAlive(password)
	if err := keychainStatus("create", status); err != nil {
		return nil, err
	}
	if ref == 0 {
		return nil, ErrUnavailable
	}
	driver := &macKeychainDriver{api: keychainLoader.api, keychain: ref}
	runtime.SetFinalizer(driver, func(d *macKeychainDriver) { d.api.cfRelease(d.keychain) })
	return NewStore(credentialVault{driver: driver}), nil
}

// SetMacKeychainLocked targets only the given file-based keychain. Unlocking
// uses the supplied password and disables system authentication prompts.
func SetMacKeychainLocked(path string, locked bool, password []byte) error {
	if path == "" || (!locked && len(password) == 0) {
		return errors.New("keychain path and unlock password are required")
	}
	keychainLoader.Do(func() { keychainLoader.api, keychainLoader.err = loadKeychainAPI() })
	if keychainLoader.err != nil {
		return keychainLoader.err
	}
	a := keychainLoader.api
	var ref uintptr
	pathBytes := append([]byte(path), 0)
	if err := keychainStatus("open", a.secKeychainOpen(&pathBytes[0], &ref)); err != nil {
		return err
	}
	if ref == 0 {
		return ErrUnavailable
	}
	defer a.cfRelease(ref)
	if locked {
		return keychainStatus("lock", a.secKeychainLock(ref))
	}
	status := a.secKeychainUnlock(ref, uint32(len(password)), &password[0], true)
	runtime.KeepAlive(password)
	return keychainStatus("unlock", status)
}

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
		{cf, "CFArrayCreate", &a.cfArrayCreate},
		{cf, "CFRelease", &a.cfRelease},
		{libSystem, "memcpy", &a.copyMemory},
		{sec, "SecItemAdd", &a.secItemAdd},
		{sec, "SecItemUpdate", &a.secItemUpdate},
		{sec, "SecItemCopyMatching", &a.secItemCopyMatching},
		{sec, "SecItemDelete", &a.secItemDelete},
		{sec, "SecKeychainCreate", &a.secKeychainCreate},
		{sec, "SecKeychainOpen", &a.secKeychainOpen},
		{sec, "SecKeychainLock", &a.secKeychainLock},
		{sec, "SecKeychainUnlock", &a.secKeychainUnlock},
		{sec, "SecKeychainGetStatus", &a.secKeychainGetStatus},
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
		{cf, "kCFTypeArrayCallBacks", &a.arrayCallbacks, true},
		{cf, "kCFBooleanTrue", &a.booleanTrue, false},
		{sec, "kSecClass", &a.secClass, false},
		{sec, "kSecClassGenericPassword", &a.genericPassword, false},
		{sec, "kSecAttrService", &a.attrService, false},
		{sec, "kSecAttrAccount", &a.attrAccount, false},
		{sec, "kSecValueData", &a.valueData, false},
		{sec, "kSecReturnData", &a.returnData, false},
		{sec, "kSecUseKeychain", &a.useKeychain, false},
		{sec, "kSecMatchSearchList", &a.matchSearchList, false},
		{sec, "kSecUseAuthenticationUI", &a.useAuthenticationUI, false},
		{sec, "kSecUseAuthenticationUIFail", &a.authenticationUIFail, false},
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

func (d macKeychainDriver) query(target string, returnData bool) (uintptr, error) {
	a := d.api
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
	if d.keychain != 0 {
		list := a.cfArrayCreate(0, &d.keychain, 1, a.arrayCallbacks)
		if list == 0 {
			return 0, ErrUnavailable
		}
		defer a.cfRelease(list)
		keys = append(keys, a.matchSearchList, a.useAuthenticationUI)
		values = append(values, list, a.authenticationUIFail)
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

// SecItemCopyMatching may block in the Security Server while a file-based
// keychain is locked, even with kSecUseAuthenticationUIFail. Check its status
// first for explicitly scoped keychains, so a locked vault fails closed.
func (d macKeychainDriver) available() error {
	if d.keychain == 0 {
		return nil
	}
	var status uint32
	if code := d.api.secKeychainGetStatus(d.keychain, &status); code != 0 {
		return fmt.Errorf("%w: macOS Keychain status failed (OSStatus %d)", ErrUnavailable, code)
	}
	if status&keychainUnlocked == 0 {
		return ErrUnavailable
	}
	return nil
}

func (d macKeychainDriver) write(target string, secret []byte) error {
	if err := d.available(); err != nil {
		return err
	}
	a := d.api
	query, err := d.query(target, false)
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
	keys := []uintptr{a.secClass, a.attrService, a.attrAccount, a.valueData}
	values := []uintptr{a.genericPassword, service, account, data}
	if d.keychain != 0 {
		keys = append(keys, a.useKeychain, a.useAuthenticationUI)
		values = append(values, d.keychain, a.authenticationUIFail)
	}
	attributes, err := a.dictionary(keys, values)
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
	if err := d.available(); err != nil {
		return nil, err
	}
	a := d.api
	query, err := d.query(target, true)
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
	if err := d.available(); err != nil {
		return err
	}
	query, err := d.query(target, false)
	if err != nil {
		return err
	}
	defer d.api.cfRelease(query)
	return keychainStatus("delete", d.api.secItemDelete(query))
}
