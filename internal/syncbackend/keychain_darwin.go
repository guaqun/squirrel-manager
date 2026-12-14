//go:build darwin

package syncbackend

import (
	"fmt"
	"sync"
	"unsafe"

	"github.com/ebitengine/purego"
)

var (
	secOnce sync.Once
	secErr  error

	cfStringCreateWithCString func(alloc uintptr, cStr *byte, encoding uint32) uintptr
	cfDataCreate              func(alloc uintptr, bytes *byte, length int) uintptr
	cfDataGetLength           func(theData uintptr) int
	cfDataGetBytePtr          func(theData uintptr) uintptr
	cfDictionaryCreate        func(alloc uintptr, keys *uintptr, values *uintptr, numValues int, keyCB uintptr, valCB uintptr) uintptr
	cfRelease                 func(cf uintptr)

	secItemAdd          func(attributes uintptr, result *uintptr) int32
	secItemUpdate       func(query uintptr, attributesToUpdate uintptr) int32
	secItemCopyMatching func(query uintptr, result *uintptr) int32

	kCFAllocatorDefault           uintptr
	kCFBooleanTrue                uintptr
	kCFTypeDictionaryKeyCallBacks uintptr
	kCFTypeDictionaryValCallBacks uintptr

	kSecClass                uintptr
	kSecClassGenericPassword uintptr
	kSecAttrService          uintptr
	kSecAttrAccount          uintptr
	kSecValueData            uintptr
	kSecReturnData           uintptr
	kSecMatchLimit           uintptr
	kSecMatchLimitOne        uintptr
)

const (
	kCFStringEncodingUTF8 uint32 = 0x08000100
	errSecSuccess         int32  = 0
	errSecDuplicateItem   int32  = -25299
)

func loadCFStringSym(handle uintptr, name string) (uintptr, error) {
	sym, err := purego.Dlsym(handle, name)
	if err != nil {
		return 0, err
	}
	return *(*uintptr)(*(*unsafe.Pointer)(unsafe.Pointer(&sym))), nil
}

func initSecurityFramework() error {
	secOnce.Do(func() {
		cf, err := purego.Dlopen("/System/Library/Frameworks/CoreFoundation.framework/CoreFoundation", purego.RTLD_LAZY|purego.RTLD_GLOBAL)
		if err != nil {
			secErr = err
			return
		}
		sec, err := purego.Dlopen("/System/Library/Frameworks/Security.framework/Security", purego.RTLD_LAZY|purego.RTLD_GLOBAL)
		if err != nil {
			secErr = err
			return
		}

		purego.RegisterLibFunc(&cfStringCreateWithCString, cf, "CFStringCreateWithCString")
		purego.RegisterLibFunc(&cfDataCreate, cf, "CFDataCreate")
		purego.RegisterLibFunc(&cfDataGetLength, cf, "CFDataGetLength")
		purego.RegisterLibFunc(&cfDataGetBytePtr, cf, "CFDataGetBytePtr")
		purego.RegisterLibFunc(&cfDictionaryCreate, cf, "CFDictionaryCreate")
		purego.RegisterLibFunc(&cfRelease, cf, "CFRelease")

		purego.RegisterLibFunc(&secItemAdd, sec, "SecItemAdd")
		purego.RegisterLibFunc(&secItemUpdate, sec, "SecItemUpdate")
		purego.RegisterLibFunc(&secItemCopyMatching, sec, "SecItemCopyMatching")

		if kCFAllocatorDefault, err = loadCFStringSym(cf, "kCFAllocatorDefault"); err != nil {
			secErr = err
			return
		}
		if kCFBooleanTrue, err = loadCFStringSym(cf, "kCFBooleanTrue"); err != nil {
			secErr = err
			return
		}
		if kCFTypeDictionaryKeyCallBacks, err = purego.Dlsym(cf, "kCFTypeDictionaryKeyCallBacks"); err != nil {
			secErr = err
			return
		}
		if kCFTypeDictionaryValCallBacks, err = purego.Dlsym(cf, "kCFTypeDictionaryValueCallBacks"); err != nil {
			secErr = err
			return
		}

		for _, item := range []struct {
			dst  *uintptr
			name string
		}{
			{&kSecClass, "kSecClass"},
			{&kSecClassGenericPassword, "kSecClassGenericPassword"},
			{&kSecAttrService, "kSecAttrService"},
			{&kSecAttrAccount, "kSecAttrAccount"},
			{&kSecValueData, "kSecValueData"},
			{&kSecReturnData, "kSecReturnData"},
			{&kSecMatchLimit, "kSecMatchLimit"},
			{&kSecMatchLimitOne, "kSecMatchLimitOne"},
		} {
			if *item.dst, err = loadCFStringSym(sec, item.name); err != nil {
				secErr = err
				return
			}
		}
	})
	return secErr
}

func makeCFString(s string) uintptr {
	b := append([]byte(s), 0)
	return cfStringCreateWithCString(kCFAllocatorDefault, &b[0], kCFStringEncodingUTF8)
}

func makeCFDict(keys, vals []uintptr) uintptr {
	return cfDictionaryCreate(
		kCFAllocatorDefault,
		&keys[0],
		&vals[0],
		len(keys),
		kCFTypeDictionaryKeyCallBacks,
		kCFTypeDictionaryValCallBacks,
	)
}

func keychainSetForService(service, account, secret string) error {
	if err := initSecurityFramework(); err != nil {
		return err
	}
	svcRef := makeCFString(service)
	defer cfRelease(svcRef)
	accRef := makeCFString(account)
	defer cfRelease(accRef)

	secBytes := []byte(secret)
	var dataPtr *byte
	if len(secBytes) > 0 {
		dataPtr = &secBytes[0]
	}
	dataRef := cfDataCreate(kCFAllocatorDefault, dataPtr, len(secBytes))
	defer cfRelease(dataRef)

	addQuery := makeCFDict(
		[]uintptr{kSecClass, kSecAttrService, kSecAttrAccount, kSecValueData},
		[]uintptr{kSecClassGenericPassword, svcRef, accRef, dataRef},
	)
	status := secItemAdd(addQuery, nil)
	cfRelease(addQuery)

	if status == errSecDuplicateItem {
		matchQuery := makeCFDict(
			[]uintptr{kSecClass, kSecAttrService, kSecAttrAccount},
			[]uintptr{kSecClassGenericPassword, svcRef, accRef},
		)
		updAttrs := makeCFDict(
			[]uintptr{kSecValueData},
			[]uintptr{dataRef},
		)
		status = secItemUpdate(matchQuery, updAttrs)
		cfRelease(matchQuery)
		cfRelease(updAttrs)
	}
	if status != errSecSuccess {
		return fmt.Errorf("SecItemAdd/Update 返回错误码 %d", status)
	}
	return nil
}

func keychainGetForService(service, account string) string {
	if err := initSecurityFramework(); err != nil {
		return ""
	}
	svcRef := makeCFString(service)
	defer cfRelease(svcRef)
	accRef := makeCFString(account)
	defer cfRelease(accRef)

	query := makeCFDict(
		[]uintptr{kSecClass, kSecAttrService, kSecAttrAccount, kSecReturnData, kSecMatchLimit},
		[]uintptr{kSecClassGenericPassword, svcRef, accRef, kCFBooleanTrue, kSecMatchLimitOne},
	)
	var result uintptr
	status := secItemCopyMatching(query, &result)
	cfRelease(query)
	if status != errSecSuccess || result == 0 {
		return ""
	}
	defer cfRelease(result)

	n := cfDataGetLength(result)
	if n <= 0 {
		return ""
	}
	ptr := cfDataGetBytePtr(result)
	if ptr == 0 {
		return ""
	}
	out := make([]byte, n)
	copy(out, unsafe.Slice((*byte)(*(*unsafe.Pointer)(unsafe.Pointer(&ptr))), n))
	return string(out)
}

func keychainSet(account, secret string) error {
	return keychainSetForService(keychainService, account, secret)
}

func keychainGet(account string) string {
	return keychainGetForService(keychainService, account)
}
