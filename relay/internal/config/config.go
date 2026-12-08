// Package config is the relay's folders and its relay.yaml.
package config

import (
	"cmp"
	"errors"
	"fmt"
	"io"
	"maps"
	"net"
	"net/netip"
	"os"
	"path/filepath"
	"regexp"
	"slices"

	"go.yaml.in/yaml/v3"
)

// DefaultListen is where the relay serves unless relay.yaml says otherwise: this machine only.
const DefaultListen = "127.0.0.1:8470"

// DefaultCommand is the core's command a remote runs serve with.
const DefaultCommand = "autono"

// Paths are the relay's two folders: its config (read-only to serve) and its state.
type Paths struct {
	Config, State string
}

// DefaultPaths are the XDG folders.
func DefaultPaths() Paths {
	home, _ := os.UserHomeDir()
	xdg := func(env, fallback string) string {
		if dir := os.Getenv(env); filepath.IsAbs(dir) {
			return filepath.Join(dir, "autono-relay")
		}
		return filepath.Join(home, fallback, "autono-relay")
	}
	return Paths{Config: xdg("XDG_CONFIG_HOME", ".config"), State: xdg("XDG_STATE_HOME", ".local/state")}
}

// File is relay.yaml.
func (p Paths) File() string { return filepath.Join(p.Config, "relay.yaml") }

// Users is users.json.
func (p Paths) Users() string { return filepath.Join(p.Config, "users.json") }

// Key is the relay's SSH private key; its public key is Key()+".pub".
func (p Paths) Key() string { return filepath.Join(p.State, "id_ed25519") }

// KnownHosts is the relay's own known_hosts.
func (p Paths) KnownHosts() string { return filepath.Join(p.State, "known_hosts") }

// Sessions is the sign-in sessions file.
func (p Paths) Sessions() string { return filepath.Join(p.State, "sessions.json") }

// Kept is where a core's kept state is.
func (p Paths) Kept(name string) string { return filepath.Join(p.State, "cores", name+".json") }

// ListenWarning is what's at stake serving on listen, when it's beyond this machine ("" when it isn't).
func ListenWarning(listen string) string {
	host, _, _ := net.SplitHostPort(listen)
	if ip := net.ParseIP(host); host == "localhost" || ip != nil && ip.IsLoopback() {
		return ""
	}
	return "the relay serves on " + listen + ", beyond this machine: without HTTPS in front of it, the password crosses the network readable"
}

// Remote is a core the relay reads.
type Remote struct {
	Destination string `yaml:"destination"`
	Command     string `yaml:"command"`
}

// Config is relay.yaml.
type Config struct {
	Listen string `yaml:"listen"`
	// Proxies are the addresses (or CIDRs) whose X-Forwarded-Proto and
	// X-Forwarded-For are trusted; loopback when none are given.
	Proxies []string          `yaml:"proxies,omitempty"`
	Remotes map[string]Remote `yaml:"remotes"`
}

// TrustedProxies are Proxies as prefixes, loopback when there are none.
func (c Config) TrustedProxies() ([]netip.Prefix, error) {
	if len(c.Proxies) == 0 {
		return []netip.Prefix{netip.MustParsePrefix("127.0.0.0/8"), netip.MustParsePrefix("::1/128")}, nil
	}
	var out []netip.Prefix
	for _, p := range c.Proxies {
		prefix, err := netip.ParsePrefix(p)
		if err != nil {
			addr, addrErr := netip.ParseAddr(p)
			if addrErr != nil {
				return nil, fmt.Errorf("proxies: %q isn't an address or a CIDR", p)
			}
			prefix = netip.PrefixFrom(addr, addr.BitLen())
		}
		out = append(out, prefix.Masked())
	}
	return out, nil
}

var validName = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._-]*$`)

// CheckName refuses a core's name that couldn't be a file's or a URL's part.
func CheckName(name string) error {
	if !validName.MatchString(name) {
		return fmt.Errorf("%q isn't a name: use letters, digits, '.', '_' and '-'", name)
	}
	return nil
}

// Load reads relay.yaml; a missing one is the defaults, and a remote without
// a command runs autono.
func Load(path string) (Config, error) {
	c := Config{Listen: DefaultListen, Remotes: map[string]Remote{}}
	f, err := os.Open(path)
	if errors.Is(err, os.ErrNotExist) {
		return c, nil
	}
	if err != nil {
		return c, err
	}
	defer func() { _ = f.Close() }()
	d := yaml.NewDecoder(f)
	d.KnownFields(true)
	if err := d.Decode(&c); err != nil && !errors.Is(err, io.EOF) {
		return c, fmt.Errorf("%s: %w", path, err)
	}
	if _, err := c.TrustedProxies(); err != nil {
		return c, fmt.Errorf("%s: %w", path, err)
	}
	for name, r := range c.Remotes {
		if err := CheckName(name); err != nil {
			return c, fmt.Errorf("%s: %w", path, err)
		}
		if r.Destination == "" {
			return c, fmt.Errorf("%s: remote %s has no destination", path, name)
		}
		r.Command = cmp.Or(r.Command, DefaultCommand)
		c.Remotes[name] = r
	}
	return c, nil
}

// Names are the remotes' names, sorted.
func (c Config) Names() []string {
	return slices.Sorted(maps.Keys(c.Remotes))
}

// Save writes relay.yaml.
func (c Config) Save(path string) error {
	b, err := yaml.Marshal(c)
	if err != nil {
		return err
	}
	return WriteFile(path, b, 0o640)
}

// WriteFile writes a file whole, through a temporary file, making its folder
// (mode 0750) if need be.
func WriteFile(path string, b []byte, mode os.FileMode) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o750); err != nil {
		return err
	}
	f, err := os.CreateTemp(filepath.Dir(path), "."+filepath.Base(path)+".*")
	if err != nil {
		return err
	}
	defer func() { _ = os.Remove(f.Name()) }()
	if _, err := f.Write(b); err != nil {
		_ = f.Close()
		return err
	}
	if err := errors.Join(f.Chmod(mode), f.Close()); err != nil {
		return err
	}
	return os.Rename(f.Name(), path)
}
