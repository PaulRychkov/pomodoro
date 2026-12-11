//go:build windows

package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/gorilla/websocket"
)

type CDP struct {
	conn    *websocket.Conn
	mu      sync.Mutex
	nextID  int64
	pending map[int64]chan cdpReply
	closed  chan struct{}
}

type cdpReply struct {
	Result json.RawMessage `json:"result"`
	Error  *struct {
		Message string `json:"message"`
	} `json:"error"`
}

type cdpTarget struct {
	Type string `json:"type"`
	URL  string `json:"url"`
	WS   string `json:"webSocketDebuggerUrl"`
}

func pageTarget(port int) (cdpTarget, error) {
	resp, err := (&http.Client{Timeout: 3 * time.Second}).Get(fmt.Sprintf("http://127.0.0.1:%d/json/list", port))
	if err != nil {
		return cdpTarget{}, err
	}
	defer resp.Body.Close()
	var targets []cdpTarget
	if err := json.NewDecoder(resp.Body).Decode(&targets); err != nil {
		return cdpTarget{}, err
	}
	for _, t := range targets {
		if t.Type == "page" && strings.Contains(t.URL, "wails") && t.WS != "" {
			return t, nil
		}
	}
	return cdpTarget{}, errors.New("no wails page target")
}

func DialCDP(port int, timeout time.Duration) (*CDP, error) {
	deadline := time.Now().Add(timeout)
	var last error
	for time.Now().Before(deadline) {
		t, err := pageTarget(port)
		if err == nil {
			conn, _, err := websocket.DefaultDialer.Dial(t.WS, nil)
			if err == nil {
				c := &CDP{conn: conn, pending: map[int64]chan cdpReply{}, closed: make(chan struct{})}
				go c.read()
				return c, nil
			}
			last = err
		} else {
			last = err
		}
		time.Sleep(300 * time.Millisecond)
	}
	return nil, fmt.Errorf("cdp: %w", last)
}

func (c *CDP) read() {
	defer close(c.closed)
	for {
		_, data, err := c.conn.ReadMessage()
		if err != nil {
			c.mu.Lock()
			for id, ch := range c.pending {
				close(ch)
				delete(c.pending, id)
			}
			c.mu.Unlock()
			return
		}
		var msg struct {
			ID int64 `json:"id"`
			cdpReply
		}
		if json.Unmarshal(data, &msg) != nil || msg.ID == 0 {
			continue
		}
		c.mu.Lock()
		ch := c.pending[msg.ID]
		delete(c.pending, msg.ID)
		c.mu.Unlock()
		if ch != nil {
			ch <- msg.cdpReply
		}
	}
}

func (c *CDP) Call(method string, params any, out any) error {
	c.mu.Lock()
	c.nextID++
	id := c.nextID
	ch := make(chan cdpReply, 1)
	c.pending[id] = ch
	err := c.conn.WriteJSON(map[string]any{"id": id, "method": method, "params": params})
	c.mu.Unlock()
	if err != nil {
		return fmt.Errorf("cdp %s: %w", method, err)
	}
	select {
	case r, ok := <-ch:
		if !ok {
			return fmt.Errorf("cdp %s: connection closed", method)
		}
		if r.Error != nil {
			return fmt.Errorf("cdp %s: %s", method, r.Error.Message)
		}
		if out != nil {
			return json.Unmarshal(r.Result, out)
		}
		return nil
	case <-time.After(20 * time.Second):
		c.mu.Lock()
		delete(c.pending, id)
		c.mu.Unlock()
		return fmt.Errorf("cdp %s: timeout", method)
	}
}

func (c *CDP) Eval(expr string, out any) error {
	var res struct {
		Result struct {
			Type  string          `json:"type"`
			Value json.RawMessage `json:"value"`
		} `json:"result"`
		Exception *struct {
			Text      string `json:"text"`
			Exception struct {
				Description string `json:"description"`
			} `json:"exception"`
		} `json:"exceptionDetails"`
	}
	err := c.Call("Runtime.evaluate", map[string]any{"expression": expr, "returnByValue": true, "awaitPromise": true}, &res)
	if err != nil {
		return err
	}
	if res.Exception != nil {
		return fmt.Errorf("js: %s %s", res.Exception.Text, res.Exception.Exception.Description)
	}
	if out != nil && len(res.Result.Value) > 0 {
		return json.Unmarshal(res.Result.Value, out)
	}
	return nil
}

func (c *CDP) Close() {
	_ = c.conn.Close()
	select {
	case <-c.closed:
	case <-time.After(2 * time.Second):
	}
}

type DomRect struct {
	X, Y, W, H float64
	Found      bool
}

func jsString(s string) string {
	raw, _ := json.Marshal(s)
	return string(raw)
}

func (c *CDP) Rect(selector string) (DomRect, error) {
	var out DomRect
	err := c.Eval(`(() => { const e = document.querySelector(`+jsString(selector)+`); if (!e) return {Found:false};
		const r = e.getBoundingClientRect(); return {Found:true, X:r.x, Y:r.y, W:r.width, H:r.height}; })()`, &out)
	return out, err
}

type Target struct {
	X, Y, VW, VH float64
	Found, Hit   bool
}

func (c *CDP) Target(selector string) (Target, error) {
	var out Target
	err := c.Eval(`(() => { const e = document.querySelector(`+jsString(selector)+`); if (!e) return {Found:false};
		const r = e.getBoundingClientRect(); const x = r.x + r.width/2, y = r.y + r.height/2;
		const vw = document.documentElement.clientWidth, vh = document.documentElement.clientHeight;
		const inView = x >= 0 && y >= 0 && x < vw && y < vh;
		const at = inView ? document.elementFromPoint(x, y) : null;
		return {Found:true, X:x, Y:y, VW:vw, VH:vh, Hit: !!at && (e === at || e.contains(at))}; })()`, &out)
	return out, err
}

func (c *CDP) Text(selector string) (string, error) {
	var out string
	err := c.Eval(`(() => { const e = document.querySelector(`+jsString(selector)+`); return e ? e.textContent : null; })()`, &out)
	return out, err
}

func (c *CDP) Exists(selector string) (bool, error) {
	var out bool
	err := c.Eval(`!!document.querySelector(`+jsString(selector)+`)`, &out)
	return out, err
}

func (c *CDP) Count(selector string) (int, error) {
	var out int
	err := c.Eval(`document.querySelectorAll(`+jsString(selector)+`).length`, &out)
	return out, err
}

func (c *CDP) Attr(selector, name string) (string, error) {
	var out string
	err := c.Eval(`(() => { const e = document.querySelector(`+jsString(selector)+`); return e ? (e.getAttribute(`+jsString(name)+`) ?? "") : null; })()`, &out)
	return out, err
}

func tid(id string) string { return `[data-testid="` + id + `"]` }
