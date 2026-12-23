package secrets

import (
	"bytes"
	"encoding/base64"
	"errors"
	"fmt"
	"os/exec"
	"strings"

	"github.com/BorysSerbyn/autonomator/core/internal/product"
)

type SecretService struct {
	Service string
}

var errNoSecretTool = errors.New("secret-tool isn't installed (install libsecret-tools, or your distribution's libsecret package)")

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
		if msg := strings.TrimSpace(stderr.String()); msg != "" {
			return out, fmt.Errorf("%v: %s (%s)", err, msg, keyringHint)
		}
	}
	return out, err
}

const keyringHint = "secrets are kept in the Secret Service keyring (GNOME Keyring, KWallet), which must be running " +
	"and unlocked: a desktop session unlocks it at login; without one, start and unlock it yourself"

var errLocked = errors.New("it's in the keyring, but the keyring is locked: unlock it (" + keyringHint + ")")

func (s SecretService) attrs(key string) []string {
	return []string{"service", s.Service, "account", key}
}

func (s SecretService) Get(key string) (string, error) {
	out, err := secretTool("", append([]string{"lookup"}, s.attrs(key)...)...)
	if err != nil {
		var exit *exec.ExitError
		if errors.Is(err, errNoSecretTool) {
			return "", ErrNotFound
		}
		if errors.As(err, &exit) && len(out) == 0 {
			if s.has(key) {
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

func (s SecretService) has(key string) bool {
	found, _ := secretTool("", append([]string{"search"}, s.attrs(key)...)...)
	return len(bytes.TrimSpace(found)) > 0
}

func (s SecretService) Set(key, value string) error {
	enc := encodedPrefix + base64.StdEncoding.EncodeToString([]byte(value))
	args := append([]string{"store", "--label", product.Command + ": " + key}, s.attrs(key)...)
	if _, err := secretTool(enc, args...); err != nil {
		return fmt.Errorf("secret service set %q: %w", key, err)
	}
	return nil
}

func (s SecretService) Delete(key string) error {
	if _, err := secretTool("", append([]string{"clear"}, s.attrs(key)...)...); err != nil {
		var exit *exec.ExitError
		switch {
		case errors.Is(err, errNoSecretTool):
			return nil
		case errors.As(err, &exit):
			if !s.has(key) {
				return nil
			}
			err = errLocked
		}
		return fmt.Errorf("secret service delete %q: %w", key, err)
	}
	return nil
}
