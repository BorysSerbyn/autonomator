package push

import (
	"bytes"
	"context"
	"crypto/aes"
	"crypto/cipher"
	"crypto/ecdh"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/hkdf"
	"crypto/rand"
	"crypto/sha256"
	"crypto/x509"
	"encoding/base64"
	"encoding/binary"
	"encoding/json"
	"encoding/pem"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"os"
	"regexp"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/BorysSerbyn/autonomator/relay/internal/config"
)

type vapid struct {
	key    *ecdsa.PrivateKey
	public string
}

var b64 = base64.RawURLEncoding

func loadVAPID(path string) (*vapid, error) {
	b, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
		if err != nil {
			return nil, err
		}
		der, err := x509.MarshalPKCS8PrivateKey(key)
		if err != nil {
			return nil, err
		}
		if err := config.WriteFile(path, pem.EncodeToMemory(&pem.Block{Type: "PRIVATE KEY", Bytes: der}), 0o600); err != nil {
			return nil, err
		}
		b, err = os.ReadFile(path)
		if err != nil {
			return nil, err
		}
	} else if err != nil {
		return nil, err
	}
	block, _ := pem.Decode(b)
	if block == nil {
		return nil, fmt.Errorf("%s isn't a PEM key", path)
	}
	parsed, err := x509.ParsePKCS8PrivateKey(block.Bytes)
	key, ok := parsed.(*ecdsa.PrivateKey)
	if err != nil || !ok || key.Curve != elliptic.P256() {
		return nil, fmt.Errorf("%s isn't a P-256 key", path)
	}
	public, err := key.PublicKey.Bytes()
	if err != nil {
		return nil, err
	}
	return &vapid{key: key, public: b64.EncodeToString(public)}, nil
}

func (v *vapid) authorization(endpoint *url.URL, origin string, now time.Time) (string, error) {
	claims := map[string]any{"aud": endpoint.Scheme + "://" + endpoint.Host, "exp": now.Add(12 * time.Hour).Unix()}
	if strings.HasPrefix(origin, "https://") {
		claims["sub"] = origin
	}
	body, err := json.Marshal(claims)
	if err != nil {
		return "", err
	}
	signed := b64.EncodeToString([]byte(`{"typ":"JWT","alg":"ES256"}`)) + "." + b64.EncodeToString(body)
	digest := sha256.Sum256([]byte(signed))
	r, s, err := ecdsa.Sign(rand.Reader, v.key, digest[:])
	if err != nil {
		return "", err
	}
	sig := make([]byte, 64)
	r.FillBytes(sig[:32])
	s.FillBytes(sig[32:])
	return "vapid t=" + signed + "." + b64.EncodeToString(sig) + ", k=" + v.public, nil
}

func subscriber(p256dh, auth string) (*ecdh.PublicKey, error) {
	raw, err := b64.DecodeString(strings.TrimRight(p256dh, "="))
	if err != nil {
		return nil, errors.New("a push subscription's p256dh key isn't base64url")
	}
	key, err := ecdh.P256().NewPublicKey(raw)
	if err != nil {
		return nil, errors.New("a push subscription's p256dh key isn't a P-256 point")
	}
	if secret, err := b64.DecodeString(strings.TrimRight(auth, "=")); err != nil || len(secret) != 16 {
		return nil, errors.New("a push subscription's auth secret isn't 16 bytes of base64url")
	}
	return key, nil
}

const recordSize = 4096

func encrypt(to *ecdh.PublicKey, authSecret, plaintext []byte) ([]byte, error) {
	own, err := ecdh.P256().GenerateKey(rand.Reader)
	if err != nil {
		return nil, err
	}
	shared, err := own.ECDH(to)
	if err != nil {
		return nil, err
	}
	salt := make([]byte, 16)
	if _, err := rand.Read(salt); err != nil {
		return nil, err
	}
	asPublic := own.PublicKey().Bytes()
	ikm, err := hkdf.Key(sha256.New, shared, authSecret, "WebPush: info\x00"+string(to.Bytes())+string(asPublic), 32)
	if err != nil {
		return nil, err
	}
	prk, err := hkdf.Extract(sha256.New, ikm, salt)
	if err != nil {
		return nil, err
	}
	cek, err := hkdf.Expand(sha256.New, prk, "Content-Encoding: aes128gcm\x00", 16)
	if err != nil {
		return nil, err
	}
	nonce, err := hkdf.Expand(sha256.New, prk, "Content-Encoding: nonce\x00", 12)
	if err != nil {
		return nil, err
	}
	block, err := aes.NewCipher(cek)
	if err != nil {
		return nil, err
	}
	gcm, err := cipher.NewGCM(block)
	if err != nil {
		return nil, err
	}
	if len(plaintext)+1+gcm.Overhead() > recordSize {
		return nil, errors.New("the notification is too long for Web Push")
	}
	var out bytes.Buffer
	out.Write(salt)
	_ = binary.Write(&out, binary.BigEndian, uint32(recordSize))
	out.WriteByte(byte(len(asPublic)))
	out.Write(asPublic)
	out.Write(gcm.Seal(nil, nonce, append(plaintext, 2), nil))
	return out.Bytes(), nil
}

var topicChars = regexp.MustCompile(`^[A-Za-z0-9_-]{1,32}$`)

func topic(id string) string {
	if topicChars.MatchString(id) {
		return id
	}
	sum := sha256.Sum256([]byte(id))
	return b64.EncodeToString(sum[:])[:32]
}

type payload struct {
	Title string `json:"title"`
	Body  string `json:"body,omitempty"`
	URL   string `json:"url,omitempty"`
	Tag   string `json:"tag,omitempty"`
}

const maxPlain = maxPushBody - 16 - 4 - 1 - 65 - 1 - 16

const maxPushBody = 4096

func fit(p payload) ([]byte, error) {
	for {
		var b bytes.Buffer
		enc := json.NewEncoder(&b)
		enc.SetEscapeHTML(false)
		if err := enc.Encode(p); err != nil {
			return nil, err
		}
		plain := bytes.TrimSuffix(b.Bytes(), []byte("\n"))
		over := len(plain) - maxPlain
		switch {
		case over <= 0:
			return plain, nil
		case p.Body != "":
			p.Body = shorten(p.Body, over)
		case p.URL != "":
			p.URL = ""
		case p.Title != "":
			p.Title = shorten(p.Title, over)
		default:
			return nil, errors.New("the notification is too long for Web Push")
		}
	}
}

func shorten(s string, over int) string {
	n := len(s) - over - len("…")
	for n > 0 && !utf8.RuneStart(s[n]) {
		n--
	}
	if n <= 0 {
		return ""
	}
	return s[:n] + "…"
}

func (p *Pusher) webPush(ctx context.Context, t Target, m Message) (*http.Request, error) {
	endpoint, err := url.Parse(t.URL)
	if err != nil {
		return nil, err
	}
	to, err := subscriber(t.P256dh, t.Auth)
	if err != nil {
		return nil, err
	}
	secret, _ := b64.DecodeString(strings.TrimRight(t.Auth, "="))
	plain, err := fit(payload{Title: m.Title, Body: m.Body, URL: m.Path, Tag: m.ID})
	if err != nil {
		return nil, err
	}
	body, err := encrypt(to, secret, plain)
	if err != nil {
		return nil, err
	}
	auth, err := p.vapid.authorization(endpoint, t.Origin, time.Now())
	if err != nil {
		return nil, err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, t.URL, bytes.NewReader(body))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Authorization", auth)
	req.Header.Set("Content-Type", "application/octet-stream")
	req.Header.Set("Content-Encoding", "aes128gcm")
	req.Header.Set("TTL", "86400")
	req.Header.Set("Topic", topic(m.ID))
	req.Header.Set("Urgency", "normal")
	if m.Urgent {
		req.Header.Set("Urgency", "high")
	}
	return req, nil
}
