// 仕様: docs/spec/android-direct-connection.md#切断と失敗
package usbadb

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"time"
)

// Conn shares one authenticated transport between concurrent Exec calls.
type Conn struct {
	t       Transport
	mu      sync.Mutex
	changed *sync.Cond
	streams map[uint32]*stream
	nextID  uint32
	failure error
	closing bool
	done    chan struct{}
}

type stream struct {
	service   string
	remote    uint32
	limit     int
	out       []byte
	err       error
	abandoned bool
	finished  chan struct{}
}

// drainLimit bounds how long Close waits for abandoned streams.
const drainLimit = 2 * time.Second

// NewConn takes over a transport on which Connect has succeeded.
func NewConn(t Transport) *Conn {
	c := &Conn{t: t, streams: map[uint32]*stream{}, done: make(chan struct{})}
	c.changed = sync.NewCond(&c.mu)
	go c.read()
	return c
}

func (c *Conn) Exec(ctx context.Context, service string, limit int) ([]byte, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	s := &stream{service: service, limit: limit, finished: make(chan struct{})}
	c.mu.Lock()
	if c.failure != nil || c.closing {
		err := c.failure
		c.mu.Unlock()
		if err == nil {
			err = errors.New("USB接続は閉じています")
		}
		return nil, err
	}
	c.nextID++
	id := c.nextID
	c.streams[id] = s
	err := send(c.t, cmdOPEN, id, 0, []byte(service+"\x00"))
	if err != nil {
		c.failLocked(err)
	}
	c.changed.Broadcast()
	c.mu.Unlock()
	if err != nil {
		return nil, err
	}
	select {
	case <-s.finished:
		if s.err != nil {
			return nil, s.err
		}
		return s.out, nil
	case <-ctx.Done():
		// The reader closes the stream when its next packet arrives, so that no
		// transfer is left unread.
		c.mu.Lock()
		s.abandoned, s.out = true, nil
		c.mu.Unlock()
		return nil, ctx.Err()
	}
}

func (c *Conn) read() {
	defer close(c.done)
	for {
		c.mu.Lock()
		for len(c.streams) == 0 && !c.closing && c.failure == nil {
			c.changed.Wait() // nothing is expected, so no read is left pending
		}
		stop := c.failure != nil || len(c.streams) == 0
		c.mu.Unlock()
		if stop {
			return
		}
		m, err := receive(c.t)
		c.mu.Lock()
		if err == nil {
			err = c.dispatchLocked(m)
		}
		if err != nil {
			c.failLocked(err)
		}
		c.mu.Unlock()
	}
}

// Sends happen under mu, so a header and its payload are never interleaved.
func (c *Conn) dispatchLocked(m message) error {
	id := m.arg1
	s := c.streams[id]
	if s == nil {
		return nil
	}
	switch m.command {
	case cmdOKAY:
		s.remote = m.arg0
	case cmdWRTE:
		if s.remote == 0 || m.arg0 != s.remote {
			return errors.New("ADBの応答順が不正です")
		}
		if s.abandoned {
			delete(c.streams, id)
			return send(c.t, cmdCLSE, id, s.remote, nil)
		}
		if len(s.out)+len(m.data) > s.limit {
			delete(c.streams, id)
			s.finish(errors.New("ADBの応答が上限を超えました"))
			return send(c.t, cmdCLSE, id, s.remote, nil)
		}
		s.out = append(s.out, m.data...)
		return send(c.t, cmdOKAY, id, s.remote, nil)
	case cmdCLSE:
		delete(c.streams, id)
		if s.remote == 0 {
			s.finish(fmt.Errorf("端末が要求を拒否しました: %s", s.service))
			return nil
		}
		s.finish(nil)
		return send(c.t, cmdCLSE, id, s.remote, nil)
	}
	return nil
}

func (s *stream) finish(err error) {
	s.err = err
	close(s.finished)
}

func (c *Conn) failLocked(err error) {
	if c.failure != nil {
		return
	}
	c.failure = err
	for id, s := range c.streams {
		delete(c.streams, id)
		s.finish(err)
	}
	c.changed.Broadcast()
}

// Err is non-nil once the connection can no longer be used.
func (c *Conn) Err() error {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.failure
}

// Close waits for abandoned streams to be closed. abort must unblock a pending read
// and is used only if the device stays silent.
func (c *Conn) Close(abort func()) {
	c.mu.Lock()
	c.closing = true
	for _, s := range c.streams {
		s.abandoned = true
	}
	c.changed.Broadcast()
	c.mu.Unlock()
	select {
	case <-c.done:
	case <-time.After(drainLimit):
		abort()
		<-c.done
	}
}
