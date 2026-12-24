package link

import (
	"errors"
	"io"
	"net"
	"sync"
	"time"

	"github.com/gorilla/websocket"
)

const (
	pingEvery   = 20 * time.Second
	silentFor   = 45 * time.Second
	writeWait   = 30 * time.Second
	controlWait = 10 * time.Second
	closeWait   = 2 * time.Second
	readLimit   = 4 << 20
	writeChunk  = 32 << 10

	replaced = 4001
)

type conn struct {
	ws      *websocket.Conn
	silent  time.Duration
	frame   io.Reader
	writing sync.Mutex
	once    sync.Once
	ended   chan struct{}
	cause   error
}

func newConn(ws *websocket.Conn, ping, silent time.Duration) *conn {
	c := &conn{ws: ws, silent: silent, ended: make(chan struct{})}
	ws.SetReadLimit(readLimit)
	ws.SetPongHandler(func(string) error { return c.heard() })
	ws.SetPingHandler(func(data string) error {
		if err := c.heard(); err != nil {
			return err
		}
		if err := ws.WriteControl(websocket.PongMessage, []byte(data), time.Now().Add(controlWait)); !passing(err) {
			return err
		}
		return nil
	})
	_ = c.heard()
	go c.keep(ping)
	return c
}

func passing(err error) bool {
	var timeout net.Error
	return errors.Is(err, websocket.ErrCloseSent) || errors.As(err, &timeout) && timeout.Timeout()
}

func (c *conn) heard() error { return c.ws.SetReadDeadline(time.Now().Add(c.silent)) }

func (c *conn) keep(every time.Duration) {
	ticker := time.NewTicker(every)
	defer ticker.Stop()
	for {
		select {
		case <-c.ended:
			return
		case <-ticker.C:
		}
		if err := c.ws.WriteControl(websocket.PingMessage, nil, time.Now().Add(controlWait)); err != nil && !passing(err) {
			c.end(err)
			return
		}
	}
}

func (c *conn) end(cause error) {
	c.once.Do(func() {
		c.cause = cause
		close(c.ended)
		_ = c.ws.Close()
	})
}

func (c *conn) alive() bool {
	select {
	case <-c.ended:
		return false
	default:
		return true
	}
}

func (c *conn) dismiss(code int, reason string) {
	if err := c.ws.WriteControl(websocket.CloseMessage, websocket.FormatCloseMessage(code, reason), time.Now().Add(time.Second)); err == nil {
		select {
		case <-c.ended:
		case <-time.After(closeWait):
		}
	}
	c.end(net.ErrClosed)
}

func (c *conn) Read(p []byte) (int, error) {
	for {
		if c.frame == nil {
			kind, frame, err := c.ws.NextReader()
			if err != nil {
				c.end(err)
				return 0, err
			}
			_ = c.heard()
			if kind != websocket.BinaryMessage {
				continue
			}
			c.frame = frame
		}
		n, err := c.frame.Read(p)
		if n > 0 {
			_ = c.heard()
		}
		if errors.Is(err, io.EOF) {
			c.frame = nil
			if n > 0 {
				return n, nil
			}
			continue
		}
		if err != nil {
			c.end(err)
		}
		return n, err
	}
}

func (c *conn) Write(p []byte) (int, error) {
	c.writing.Lock()
	defer c.writing.Unlock()
	sent := 0
	for sent < len(p) {
		chunk := p[sent:min(sent+writeChunk, len(p))]
		_ = c.ws.SetWriteDeadline(time.Now().Add(writeWait))
		if err := c.ws.WriteMessage(websocket.BinaryMessage, chunk); err != nil {
			c.end(err)
			return sent, err
		}
		sent += len(chunk)
	}
	return sent, nil
}

func (c *conn) Close() error {
	c.end(net.ErrClosed)
	return nil
}

func (c *conn) LocalAddr() net.Addr              { return c.ws.LocalAddr() }
func (c *conn) RemoteAddr() net.Addr             { return c.ws.RemoteAddr() }
func (c *conn) SetDeadline(time.Time) error      { return nil }
func (c *conn) SetReadDeadline(time.Time) error  { return nil }
func (c *conn) SetWriteDeadline(time.Time) error { return nil }
