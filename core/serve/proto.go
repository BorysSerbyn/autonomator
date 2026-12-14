package serve

import (
	"bufio"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"strings"
	"sync"
	"time"
)

const Protocol = 4

const Revision = 2

const (
	MaxMessage = 64 << 20
	MaxRequest = 1 << 20
)

var ErrTooBig = errors.New("a message is over the size limit")

var ErrMalformed = errors.New("not a message")

type Hello struct {
	App            string    `json:"app"`
	BundleID       string    `json:"bundleId"`
	Version        string    `json:"version"`
	Executable     string    `json:"executable"`
	OS             string    `json:"os"`
	Protocol       int       `json:"protocol"`
	Revision       int       `json:"revision,omitempty" desc:"Revision is what the server adds within its protocol (absent: 0); a\nclient never refuses one."`
	ReadOnly       bool      `json:"readOnly"`
	ReadOnlyKey    bool      `json:"readOnlyKey,omitempty" desc:"ReadOnlyKey is true when the key the session came in with is forced to\nserve --read-only: whatever a session asks for, nothing on this core may\nbe acted on with it (revision 2; before it, ReadOnly said both)."`
	StartedAt      time.Time `json:"startedAt"`
	SchedulerAlive bool      `json:"schedulerAlive"`
}

type Request struct {
	ID      int            `json:"id"`
	Command string         `json:"command"`
	Args    map[string]any `json:"args,omitempty"`
}

type Response struct {
	ID       int             `json:"id"`
	ExitCode int             `json:"exitCode"`
	Output   json.RawMessage `json:"output,omitempty"`
	Error    string          `json:"error,omitempty"`
	File     []byte          `json:"file,omitempty"`
}

func (r Response) Err() error {
	if r.ExitCode == 0 {
		return nil
	}
	if why := Printable(strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(r.Error), "Error:"))); why != "" {
		return errors.New(why)
	}
	return fmt.Errorf("it failed (exit %d)", r.ExitCode)
}

type Message[S, N any] struct {
	Type           string    `json:"type" jsonschema:"enum=hello,enum=response,enum=status,enum=notification,enum=scheduler,enum=ping"`
	Hello          *Hello    `json:"hello,omitempty"`
	Response       *Response `json:"response,omitempty"`
	Status         *S        `json:"status,omitempty"`
	Notification   *N        `json:"notification,omitempty" desc:"Notification is one notification, whole (type notification): an upsert\nby its ID."`
	Replayed       bool      `json:"replayed,omitempty" desc:"Replayed is true for one sent on connecting, which was there before the\nsession."`
	SchedulerAlive *bool     `json:"schedulerAlive,omitempty"`
}

type Conn struct {
	in  *bufio.Scanner
	mu  sync.Mutex
	out io.Writer
}

func NewConn(r io.Reader, w io.Writer, readLimit int) *Conn {
	in := bufio.NewScanner(r)
	in.Buffer(make([]byte, 0, 64<<10), readLimit+1)
	return &Conn{in: in, out: w}
}

func (c *Conn) Send(v any) error {
	b, err := json.Marshal(v)
	if err != nil {
		return err
	}
	if len(b) > MaxMessage {
		return ErrTooBig
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	_, err = c.out.Write(append(b, '\n'))
	return err
}

func (c *Conn) Receive(v any) error {
	if !c.in.Scan() {
		if errors.Is(c.in.Err(), bufio.ErrTooLong) {
			return ErrTooBig
		}
		if c.in.Err() != nil {
			return c.in.Err()
		}
		return io.EOF
	}
	if err := json.Unmarshal(c.in.Bytes(), v); err != nil {
		return fmt.Errorf("%w: %v", ErrMalformed, err)
	}
	return nil
}
