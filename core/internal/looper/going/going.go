package going

import "sync"

type Count struct {
	mu   sync.Mutex
	left int
	none chan struct{}
}

func (c *Count) Begins() {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.left++
}

func (c *Count) Ends() {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.left--; c.left == 0 && c.none != nil {
		close(c.none)
		c.none = nil
	}
}

func (c *Count) Go(do func()) {
	c.Begins()
	go func() {
		defer c.Ends()
		do()
	}()
}

func (c *Count) Any() bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.left > 0
}

func (c *Count) Wait() {
	c.mu.Lock()
	if c.left == 0 {
		c.mu.Unlock()
		return
	}
	if c.none == nil {
		c.none = make(chan struct{})
	}
	none := c.none
	c.mu.Unlock()
	<-none
}
