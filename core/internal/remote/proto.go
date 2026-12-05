// Package remote is the serve protocol: one core's session with another.
package remote

import (
	"bufio"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"sync"
	"time"

	"github.com/BorysSerbyn/autonomator/core/internal/notifications"
	"github.com/BorysSerbyn/autonomator/core/internal/runstatus"
)

// Protocol is the serve protocol's version.
const Protocol = 1

const maxMessage = 64 << 20

// ErrTooBig is a message over the protocol's size cap.
var ErrTooBig = fmt.Errorf("a message is over %d MiB", maxMessage>>20)

// Hello is serve's first message.
type Hello struct {
	App            string    `json:"app"`
	BundleID       string    `json:"bundleId"`
	Version        string    `json:"version"`
	Protocol       int       `json:"protocol"`
	ReadOnly       bool      `json:"readOnly"`
	StartedAt      time.Time `json:"startedAt"`
	SchedulerAlive bool      `json:"schedulerAlive"`
}

// Request is a CLI command for serve to run.
type Request struct {
	ID      int            `json:"id"`
	Command string         `json:"command"`
	Args    map[string]any `json:"args,omitempty"`
}

// Response answers the request with the same ID.
type Response struct {
	ID       int             `json:"id"`
	ExitCode int             `json:"exitCode"`
	Output   json.RawMessage `json:"output,omitempty"`
	Error    string          `json:"error,omitempty"`
	File     []byte          `json:"file,omitempty"`
}

// Message is what serve sends: Type says which of its fields is set.
type Message struct {
	Type           string                      `json:"type" jsonschema:"enum=hello,enum=response,enum=status,enum=notification,enum=scheduler,enum=ping"`
	Hello          *Hello                      `json:"hello,omitempty"`
	Response       *Response                   `json:"response,omitempty"`
	Status         *runstatus.Status           `json:"status,omitempty"`
	Notification   *notifications.Notification `json:"notification,omitempty"`
	SchedulerAlive *bool                       `json:"schedulerAlive,omitempty"`
}

// Conn is one end of a session: newline-delimited JSON both ways.
type Conn struct {
	in  *bufio.Scanner
	mu  sync.Mutex
	out io.Writer
}

// NewConn reads messages from r and writes them to w.
func NewConn(r io.Reader, w io.Writer) *Conn {
	in := bufio.NewScanner(r)
	in.Buffer(make([]byte, 64<<10), maxMessage+1)
	return &Conn{in: in, out: w}
}

// Send writes one message.
func (c *Conn) Send(v any) error {
	b, err := json.Marshal(v)
	if err != nil {
		return err
	}
	if len(b) > maxMessage {
		return ErrTooBig
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	_, err = c.out.Write(append(b, '\n'))
	return err
}

// Receive reads one message into v; io.EOF when the other end is gone.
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
	return json.Unmarshal(c.in.Bytes(), v)
}
