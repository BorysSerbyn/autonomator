package secrets

import (
	"encoding/base64"
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"unsafe"

	"golang.org/x/sys/windows"

	"github.com/BorysSerbyn/autonomator/core/internal/product"
)

// CredentialManager stores secrets as generic credentials in Windows
// Credential Manager, one per key, its target "<service>:<key>". A
// credential holds at most credBlobMax bytes, less than some OAuth tokens:
// a longer value is kept in parts, the key's own credential saying how many
// ("<service>:<key>#1", "#2", …). Values are base64-encoded like the
// Keychain's; values stored by hand are returned as-is.
type CredentialManager struct {
	Service string
}

// credBlobMax is CRED_MAX_CREDENTIAL_BLOB_SIZE.
const credBlobMax = 5 * 512

// partsPrefix marks a credential whose value is in parts.
const partsPrefix = "parts:"

// credStore is the Credential Manager calls (tests replace it).
var credStore credentials = winCredentials{}

// credentials reads, writes and deletes generic credentials by target.
type credentials interface {
	read(target string) ([]byte, error) // ErrNotFound when there's none
	write(target, user string, blob []byte) error
	delete(target string) error // ErrNotFound when there's none
	// targets lists the targets matching filter ("<prefix>*").
	targets(filter string) ([]string, error)
}

func (c CredentialManager) target(key string) string { return c.Service + ":" + key }

func partTarget(target string, i int) string { return target + "#" + strconv.Itoa(i) }

// Get implements Store.
func (c CredentialManager) Get(key string) (string, error) {
	target := c.target(key)
	b, err := credStore.read(target)
	if err != nil {
		if errors.Is(err, ErrNotFound) {
			return "", err
		}
		return "", fmt.Errorf("credential manager get %q: %w", key, err)
	}
	v := string(b)
	if n, ok := strings.CutPrefix(v, partsPrefix); ok {
		count, err := strconv.Atoi(n)
		if err != nil || count < 1 {
			return "", fmt.Errorf("credential manager get %q: corrupt value", key)
		}
		var sb strings.Builder
		for i := 1; i <= count; i++ {
			part, err := credStore.read(partTarget(target, i))
			if err != nil {
				return "", fmt.Errorf("credential manager get %q (part %d): %w", key, i, err)
			}
			sb.Write(part)
		}
		v = sb.String()
	}
	if enc, ok := strings.CutPrefix(v, encodedPrefix); ok {
		b, err := base64.StdEncoding.DecodeString(enc)
		if err != nil {
			return "", fmt.Errorf("credential manager get %q: corrupt value: %w", key, err)
		}
		return string(b), nil
	}
	return v, nil
}

// Set implements Store. A shorter value than before leaves no parts behind.
func (c CredentialManager) Set(key, value string) error {
	target := c.target(key)
	enc := []byte(encodedPrefix + base64.StdEncoding.EncodeToString([]byte(value)))
	user := product.Command + ": " + key
	old := c.parts(target)
	if len(enc) <= credBlobMax {
		if err := credStore.write(target, user, enc); err != nil {
			return fmt.Errorf("credential manager set %q: %w", key, err)
		}
		c.deleteParts(target, 1, old)
		return nil
	}
	count := 0
	for rest := enc; len(rest) > 0; {
		n := min(len(rest), credBlobMax)
		count++
		if err := credStore.write(partTarget(target, count), user, rest[:n]); err != nil {
			return fmt.Errorf("credential manager set %q (part %d): %w", key, count, err)
		}
		rest = rest[n:]
	}
	if err := credStore.write(target, user, []byte(partsPrefix+strconv.Itoa(count))); err != nil {
		return fmt.Errorf("credential manager set %q: %w", key, err)
	}
	c.deleteParts(target, count+1, old)
	return nil
}

// Delete implements Store. Deleting a missing key is not an error.
func (c CredentialManager) Delete(key string) error {
	target := c.target(key)
	old := c.parts(target)
	if err := credStore.delete(target); err != nil && !errors.Is(err, ErrNotFound) {
		return fmt.Errorf("credential manager delete %q: %w", key, err)
	}
	c.deleteParts(target, 1, old)
	return nil
}

// Keys implements Lister: the keys of the service's credentials (a value
// kept in parts is one key).
func (c CredentialManager) Keys() ([]string, error) {
	targets, err := credStore.targets(c.Service + ":*")
	if err != nil {
		return nil, fmt.Errorf("credential manager list: %w", err)
	}
	all := map[string]bool{}
	for _, t := range targets {
		all[t] = true
	}
	var keys []string
	for _, t := range targets {
		if base, n, ok := strings.Cut(t, "#"); ok && all[base] {
			if _, err := strconv.Atoi(n); err == nil {
				continue // a part of base's value
			}
		}
		keys = append(keys, strings.TrimPrefix(t, c.Service+":"))
	}
	slices.Sort(keys)
	return keys, nil
}

// parts is how many parts the value at target is kept in (0: none).
func (c CredentialManager) parts(target string) int {
	b, err := credStore.read(target)
	if err != nil {
		return 0
	}
	n, ok := strings.CutPrefix(string(b), partsPrefix)
	if !ok {
		return 0
	}
	count, _ := strconv.Atoi(n)
	return count
}

// deleteParts deletes target's parts from..to.
func (c CredentialManager) deleteParts(target string, from, to int) {
	for i := from; i <= to; i++ {
		_ = credStore.delete(partTarget(target, i))
	}
}

// winCredentials is the real Credential Manager (advapi32).
type winCredentials struct{}

var (
	advapi32       = windows.NewLazySystemDLL("advapi32.dll")
	procCredReadW  = advapi32.NewProc("CredReadW")
	procCredWriteW = advapi32.NewProc("CredWriteW")
	procCredDelete = advapi32.NewProc("CredDeleteW")
	procCredFree   = advapi32.NewProc("CredFree")
	procCredEnum   = advapi32.NewProc("CredEnumerateW")
)

const (
	credTypeGeneric         = 1
	credPersistLocalMachine = 2
)

// credential is CREDENTIALW.
type credential struct {
	Flags              uint32
	Type               uint32
	TargetName         *uint16
	Comment            *uint16
	LastWritten        windows.Filetime
	CredentialBlobSize uint32
	CredentialBlob     *byte
	Persist            uint32
	AttributeCount     uint32
	Attributes         uintptr
	TargetAlias        *uint16
	UserName           *uint16
}

func (winCredentials) read(target string) ([]byte, error) {
	t, err := windows.UTF16PtrFromString(target)
	if err != nil {
		return nil, err
	}
	var cred *credential
	r, _, err := procCredReadW.Call(uintptr(unsafe.Pointer(t)), credTypeGeneric, 0, uintptr(unsafe.Pointer(&cred)))
	if r == 0 {
		if errors.Is(err, windows.ERROR_NOT_FOUND) {
			return nil, ErrNotFound
		}
		return nil, err
	}
	defer procCredFree.Call(uintptr(unsafe.Pointer(cred))) //nolint:errcheck // CredFree returns nothing
	if cred.CredentialBlobSize == 0 {
		return []byte{}, nil
	}
	return append([]byte(nil), unsafe.Slice(cred.CredentialBlob, cred.CredentialBlobSize)...), nil
}

func (winCredentials) write(target, user string, blob []byte) error {
	t, err := windows.UTF16PtrFromString(target)
	if err != nil {
		return err
	}
	u, err := windows.UTF16PtrFromString(user)
	if err != nil {
		return err
	}
	cred := credential{
		Type: credTypeGeneric, TargetName: t, UserName: u,
		CredentialBlobSize: uint32(len(blob)), Persist: credPersistLocalMachine,
	}
	if len(blob) > 0 {
		cred.CredentialBlob = &blob[0]
	}
	if r, _, err := procCredWriteW.Call(uintptr(unsafe.Pointer(&cred)), 0); r == 0 {
		return err
	}
	return nil
}

func (winCredentials) delete(target string) error {
	t, err := windows.UTF16PtrFromString(target)
	if err != nil {
		return err
	}
	if r, _, err := procCredDelete.Call(uintptr(unsafe.Pointer(t)), credTypeGeneric, 0); r == 0 {
		if errors.Is(err, windows.ERROR_NOT_FOUND) {
			return ErrNotFound
		}
		return err
	}
	return nil
}

func (winCredentials) targets(filter string) ([]string, error) {
	f, err := windows.UTF16PtrFromString(filter)
	if err != nil {
		return nil, err
	}
	var count uint32
	var creds **credential
	r, _, err := procCredEnum.Call(uintptr(unsafe.Pointer(f)), 0, uintptr(unsafe.Pointer(&count)), uintptr(unsafe.Pointer(&creds)))
	if r == 0 {
		if errors.Is(err, windows.ERROR_NOT_FOUND) {
			return nil, nil
		}
		return nil, err
	}
	defer procCredFree.Call(uintptr(unsafe.Pointer(creds))) //nolint:errcheck // CredFree returns nothing
	var out []string
	for _, c := range unsafe.Slice(creds, count) {
		if c.Type == credTypeGeneric {
			out = append(out, windows.UTF16PtrToString(c.TargetName))
		}
	}
	return out, nil
}
