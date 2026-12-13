package wire

import (
	"bufio"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"strings"
	"sync"
	"unicode"
)

const Protocol = 4

const maxMessage = 64 << 20

func (r Response) Err() error {
	if r.ExitCode == 0 {
		return nil
	}
	if why := Printable(strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(r.Error), "Error:"))); why != "" {
		return errors.New(why)
	}
	return fmt.Errorf("it failed (exit %d)", r.ExitCode)
}

type Conn struct {
	in  *bufio.Scanner
	mu  sync.Mutex
	out io.Writer
}

func NewConn(r io.Reader, w io.Writer) *Conn {
	in := bufio.NewScanner(r)
	in.Buffer(make([]byte, 0, 64<<10), maxMessage+1)
	return &Conn{in: in, out: w}
}

func (c *Conn) Send(v any) error {
	b, err := json.Marshal(v)
	if err != nil {
		return err
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	_, err = c.out.Write(append(b, '\n'))
	return err
}

func (c *Conn) Receive(v any) error {
	if !c.in.Scan() {
		if err := c.in.Err(); err != nil {
			return err
		}
		return io.EOF
	}
	return json.Unmarshal(c.in.Bytes(), v)
}

func Printable(s string) string {
	return strings.Map(func(r rune) rune {
		if unicode.IsControl(r) {
			return -1
		}
		return r
	}, s)
}
