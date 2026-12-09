package sshkey

import (
	"crypto/ed25519"
	"crypto/rand"
	"encoding/pem"
	"errors"
	"fmt"
	"os"
	"strings"

	"golang.org/x/crypto/ssh"

	"github.com/BorysSerbyn/autonomator/relay/internal/config"
	"github.com/BorysSerbyn/autonomator/relay/internal/session"
)

const comment = "autono-relay"

func Ensure(path string) (string, error) {
	if pub, err := Public(path); !errors.Is(err, os.ErrNotExist) {
		return pub, err
	}
	pub, priv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		return "", err
	}
	block, err := ssh.MarshalPrivateKey(priv, comment)
	if err != nil {
		return "", err
	}
	sshPub, err := ssh.NewPublicKey(pub)
	if err != nil {
		return "", err
	}
	line := strings.TrimSpace(string(ssh.MarshalAuthorizedKey(sshPub))) + " " + comment
	if err := config.WriteFile(path, pem.EncodeToMemory(block), 0o600); err != nil {
		return "", err
	}
	if err := config.WriteFile(path+".pub", []byte(line+"\n"), 0o644); err != nil {
		return "", err
	}
	return line, nil
}

func Public(path string) (string, error) {
	b, err := os.ReadFile(path + ".pub")
	if err != nil {
		return "", err
	}
	if _, _, _, _, err := ssh.ParseAuthorizedKey(b); err != nil {
		return "", fmt.Errorf("%s.pub: %w", path, err)
	}
	return strings.TrimSpace(string(b)), nil
}

func AuthorizedKeysLine(command, public string) string {
	forced := session.ShellWord(command) + " serve --read-only"
	return `restrict,command="` + strings.ReplaceAll(forced, `"`, `\"`) + `" ` + public
}
