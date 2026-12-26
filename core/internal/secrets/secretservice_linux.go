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

var errLocked = fmt.Errorf("%w: unlock it (%s)", ErrLocked, keyringHint)

func (s SecretService) ask(verb, key string) ([]byte, error) {
	return secretTool("", verb, "service", s.Service, "account", key)
}

func (s SecretService) reach(verb, key string) ([]byte, error) {
	out, err := s.ask(verb, key)
	var exit *exec.ExitError
	switch {
	case errors.Is(err, errNoSecretTool):
		return nil, ErrNotFound
	case !errors.As(err, &exit) || len(out) > 0:
		return out, err
	}
	switch there, locked := s.search(key); {
	case !there:
		return nil, ErrNotFound
	case locked:
		return nil, errLocked
	}
	return s.ask(verb, key)
}

func (s SecretService) search(key string) (there, locked bool) {
	found, _ := s.ask("search", key)
	return len(bytes.TrimSpace(found)) > 0, !bytes.Contains(found, []byte("\nsecret = "))
}

func (s SecretService) Get(key string) (string, error) {
	out, err := s.reach("lookup", key)
	if errors.Is(err, ErrNotFound) {
		return "", ErrNotFound
	}
	if err != nil {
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

func (s SecretService) Set(key, value string) error {
	enc := encodedPrefix + base64.StdEncoding.EncodeToString([]byte(value))
	if _, err := secretTool(enc, "store", "--label", product.Command+": "+key, "service", s.Service, "account", key); err != nil {
		return fmt.Errorf("secret service set %q: %w", key, err)
	}
	return nil
}

func (s SecretService) Delete(key string) error {
	if _, err := s.reach("clear", key); err != nil && !errors.Is(err, ErrNotFound) {
		return fmt.Errorf("secret service delete %q: %w", key, err)
	}
	return nil
}
