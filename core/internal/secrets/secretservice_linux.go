package secrets

import (
	"bytes"
	"encoding/base64"
	"errors"
	"fmt"
	"os/exec"
	"slices"
	"strings"

	"github.com/BorysSerbyn/autonomator/core/internal/product"
)

// SecretService stores secrets in the Secret Service keyring, one item per
// key, all with one service attribute, through libsecret's `secret-tool`
// (package libsecret-tools; no cgo). Values are base64-encoded like the
// Keychain's, so any content survives; values stored by hand are returned as-is.
type SecretService struct {
	Service string
}

// errNoSecretTool: without secret-tool nothing can be stored, so nothing is
// found or deleted either; storing says what to install.
var errNoSecretTool = errors.New("secret-tool isn't installed (install libsecret-tools, or your distribution's libsecret package)")

// secretTool runs secret-tool (tests replace it).
var secretTool = func(stdin string, args ...string) (stdout []byte, err error) {
	cmd := exec.Command("secret-tool", args...)
	cmd.Stdin = strings.NewReader(stdin)
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	out, err := cmd.Output()
	if err != nil {
		if errors.Is(err, exec.ErrNotFound) {
			return nil, errNoSecretTool
		}
		// A message means it failed (no keyring, D-Bus); a bare non-zero
		// exit means nothing matched (lookup, clear).
		if msg := strings.TrimSpace(stderr.String()); msg != "" {
			return out, fmt.Errorf("%v: %s (%s)", err, msg, keyringHint)
		}
	}
	return out, err
}

// keyringHint says what secret-tool needs, for its errors.
const keyringHint = "secrets are kept in the Secret Service keyring (GNOME Keyring, KWallet), which must be running " +
	"and unlocked: a desktop session unlocks it at login; without one, start and unlock it yourself"

// errLocked: the item is there, but the keyring holding it is locked (or its
// unlock prompt was dismissed or couldn't be shown).
var errLocked = errors.New("it's in the keyring, but the keyring is locked: unlock it (" + keyringHint + ")")

func (s SecretService) attrs(key string) []string {
	return []string{"service", s.Service, "account", key}
}

// Get implements Store. secret-tool lookup fails, printing nothing, both
// when there's no such item and when its keyring is locked (and isn't
// unlocked: no prompt can be shown, or it's dismissed); search, which lists
// locked items too, tells the two apart.
func (s SecretService) Get(key string) (string, error) {
	out, err := secretTool("", append([]string{"lookup"}, s.attrs(key)...)...)
	if err != nil {
		var exit *exec.ExitError
		if errors.Is(err, errNoSecretTool) {
			return "", ErrNotFound
		}
		if errors.As(err, &exit) && len(out) == 0 {
			if found, _ := secretTool("", append([]string{"search"}, s.attrs(key)...)...); len(bytes.TrimSpace(found)) > 0 {
				return "", fmt.Errorf("secret service get %q: %w", key, errLocked)
			}
			return "", ErrNotFound
		}
		return "", fmt.Errorf("secret service get %q: %w", key, err)
	}
	v := strings.TrimRight(string(out), "\n")
	if enc, ok := strings.CutPrefix(v, encodedPrefix); ok {
		b, err := base64.StdEncoding.DecodeString(enc)
		if err != nil {
			return "", fmt.Errorf("secret service get %q: corrupt value: %w", key, err)
		}
		return string(b), nil
	}
	return v, nil
}

// Set implements Store. The value goes on stdin, never argv.
func (s SecretService) Set(key, value string) error {
	enc := encodedPrefix + base64.StdEncoding.EncodeToString([]byte(value))
	args := append([]string{"store", "--label", product.Command + ": " + key}, s.attrs(key)...)
	if _, err := secretTool(enc, args...); err != nil {
		return fmt.Errorf("secret service set %q: %w", key, err)
	}
	return nil
}

// secretToolSearch runs `secret-tool search`, which prints each item's
// label (and secret, when unlocked) on stdout and its attributes on stderr:
// both, together (tests replace it).
var secretToolSearch = func(args ...string) ([]byte, error) {
	out, err := exec.Command("secret-tool", append([]string{"search"}, args...)...).CombinedOutput()
	if errors.Is(err, exec.ErrNotFound) {
		return nil, errNoSecretTool
	}
	return out, err
}

// Keys implements Lister: the accounts of the items under the service,
// locked ones too (`secret-tool search --all` lists their attributes).
func (s SecretService) Keys() ([]string, error) {
	out, err := secretToolSearch("--all", "service", s.Service)
	if err != nil {
		var exit *exec.ExitError
		if errors.Is(err, errNoSecretTool) || (errors.As(err, &exit) && !strings.Contains(string(out), "attribute.")) {
			return nil, nil // nothing stored, or nothing matched
		}
		return nil, fmt.Errorf("secret service list: %w (%s)", err, keyringHint)
	}
	var keys []string
	for _, line := range strings.Split(string(out), "\n") {
		if k, ok := strings.CutPrefix(strings.TrimSpace(line), "attribute.account = "); ok && k != "" {
			keys = append(keys, k)
		}
	}
	slices.Sort(keys)
	return slices.Compact(keys), nil
}

// Delete implements Store. Deleting a missing key is not an error.
func (s SecretService) Delete(key string) error {
	if _, err := secretTool("", append([]string{"clear"}, s.attrs(key)...)...); err != nil {
		var exit *exec.ExitError
		if errors.Is(err, errNoSecretTool) || errors.As(err, &exit) {
			return nil // clear fails when nothing matched
		}
		return fmt.Errorf("secret service delete %q: %w", key, err)
	}
	return nil
}
