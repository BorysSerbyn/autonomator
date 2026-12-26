package engine

import "sync"

type coalesced struct {
	turn  sync.Mutex
	mu    sync.Mutex
	begun int
	ended int
}

func (c *coalesced) sinceAsked(do func() error) error {
	c.mu.Lock()
	asked := c.begun
	c.mu.Unlock()
	c.turn.Lock()
	defer c.turn.Unlock()
	c.mu.Lock()
	done := c.ended > asked
	c.mu.Unlock()
	if done {
		return nil
	}
	return c.inTurn(do)
}

func (c *coalesced) anyway(do func() error) error {
	c.turn.Lock()
	defer c.turn.Unlock()
	return c.inTurn(do)
}

func (c *coalesced) inTurn(do func() error) error {
	c.mu.Lock()
	c.begun++
	n := c.begun
	c.mu.Unlock()
	err := do()
	if err == nil {
		c.mu.Lock()
		c.ended = n
		c.mu.Unlock()
	}
	return err
}
