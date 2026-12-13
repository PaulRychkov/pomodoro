//go:build windows

package main

import (
	"errors"
	"fmt"
	"io"
	"net"
	"net/url"
	"os"
	"strings"
	"sync"
	"time"

	"gorm.io/driver/postgres"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"

	"github.com/PaulRychkov/pomodoro/internal/migrate"
)

const (
	hubTemplate = "bench_template"
	hubLiveCopy = "live_copy"
	hubLive     = "bench_live"
	linkAddr    = "127.0.0.1:18094"
	linkDelay   = 250 * time.Millisecond
	linkChunk   = 16 << 10
)

type Hub struct {
	admin url.URL
	db    *gorm.DB
	Link  *Link
}

func OpenHub(file string) (*Hub, error) {
	raw, err := os.ReadFile(file)
	if err != nil {
		return nil, err
	}
	admin, err := url.Parse(strings.TrimSpace(string(raw)))
	if err != nil {
		return nil, fmt.Errorf("hub address: %w", err)
	}
	h := &Hub{admin: *admin}
	if h.db, err = openPostgres(admin.String()); err != nil {
		return nil, err
	}
	if err := h.create(hubTemplate, ""); err != nil {
		return nil, err
	}
	if err := migrate.Up(h.url(hubTemplate)); err != nil {
		return nil, fmt.Errorf("migrations on an empty database: %w", err)
	}
	if err := h.create(hubLive, hubLiveCopy); err != nil {
		return nil, err
	}
	if err := migrate.Up(h.url(hubLive)); err != nil {
		return nil, fmt.Errorf("migrations on a copy of the live database: %w", err)
	}
	h.Link, err = OpenLink(linkAddr, admin.Host)
	return h, err
}

func openPostgres(dsn string) (*gorm.DB, error) {
	return gorm.Open(postgres.Open(dsn), &gorm.Config{Logger: logger.Default.LogMode(logger.Silent)})
}

func (h *Hub) url(name string) string {
	u := h.admin
	u.Path = "/" + name
	return u.String()
}

func (h *Hub) create(name, template string) error {
	for _, stmt := range []string{
		fmt.Sprintf(`DROP DATABASE IF EXISTS %q WITH (FORCE)`, name),
		fmt.Sprintf(`CREATE DATABASE %q`, name),
	} {
		if template != "" && strings.HasPrefix(stmt, "CREATE") {
			stmt += fmt.Sprintf(` TEMPLATE %q`, template)
		}
		if err := h.db.Exec(stmt).Error; err != nil {
			return fmt.Errorf("%s: %w", stmt, err)
		}
	}
	return nil
}

func (h *Hub) Drop(name string) {
	_ = h.db.Exec(fmt.Sprintf(`DROP DATABASE IF EXISTS %q WITH (FORCE)`, name)).Error
}

func (h *Hub) Env(name string) map[string]string {
	password, _ := h.admin.User.Password()
	host, port, _ := net.SplitHostPort(linkAddr)
	return map[string]string{
		"POMO_DB_DRIVER": "postgres", "POMO_DB_HOST": host, "POMO_DB_PORT": port, "POMO_DB_NAME": name,
		"POMO_DB_USER": h.admin.User.Username(), "POMO_DB_PASSWORD": password, "POMO_DB_SSLMODE": "disable",
	}
}

func (h *Hub) Count(name, query string, args ...any) (int, error) {
	db, err := openPostgres(h.url(name))
	if err != nil {
		return 0, err
	}
	if raw, err := db.DB(); err == nil {
		defer raw.Close()
	}
	n := 0
	return n, db.Raw(query, args...).Scan(&n).Error
}

type Link struct {
	target string
	mu     sync.Mutex
	delay  time.Duration
	down   bool
	frozen bool
	conns  map[net.Conn]bool
	passed int
}

func OpenLink(addr, target string) (*Link, error) {
	ln, err := net.Listen("tcp", addr)
	if err != nil {
		return nil, fmt.Errorf("slow link: %w", err)
	}
	l := &Link{target: target, conns: map[net.Conn]bool{}}
	l.Mend()
	go func() {
		for {
			c, err := ln.Accept()
			if errors.Is(err, net.ErrClosed) {
				return
			}
			if err == nil {
				go l.serve(c)
			}
		}
	}()
	return l, nil
}

func (l *Link) set(change func()) {
	l.mu.Lock()
	defer l.mu.Unlock()
	change()
}

func (l *Link) Mend() { l.set(func() { l.delay, l.down, l.frozen = linkDelay, false, false }) }

func (l *Link) Freeze() { l.set(func() { l.frozen = true }) }

func (l *Link) Cut() {
	l.set(func() {
		l.down = true
		for c := range l.conns {
			_ = c.Close()
		}
	})
}

func (l *Link) Break() {
	l.set(func() {
		for c := range l.conns {
			_ = c.Close()
		}
	})
}

func (l *Link) Passed() int {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.passed
}

func (l *Link) track(c net.Conn, on bool) bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	if !on {
		delete(l.conns, c)
		return true
	}
	if l.down {
		return false
	}
	l.conns[c] = true
	return true
}

func (l *Link) serve(near net.Conn) {
	defer near.Close()
	if !l.track(near, true) {
		return
	}
	defer l.track(near, false)
	far, err := net.DialTimeout("tcp", l.target, 10*time.Second)
	if err != nil {
		return
	}
	defer far.Close()
	done := make(chan struct{}, 2)
	go func() { l.carry(far, near); done <- struct{}{} }()
	go func() { l.carry(near, far); done <- struct{}{} }()
	<-done
}

type parcel struct {
	data []byte
	due  time.Time
}

func (l *Link) carry(to io.Writer, from io.Reader) {
	queue := make(chan parcel, 256)
	go func() {
		defer close(queue)
		for {
			buf := make([]byte, linkChunk)
			n, err := from.Read(buf)
			if n > 0 {
				l.mu.Lock()
				due := time.Now().Add(l.delay)
				l.mu.Unlock()
				queue <- parcel{data: buf[:n], due: due}
			}
			if err != nil {
				return
			}
		}
	}()
	for p := range queue {
		time.Sleep(time.Until(p.due))
		for l.stalled() {
			time.Sleep(50 * time.Millisecond)
		}
		if _, err := to.Write(p.data); err != nil {
			return
		}
		l.set(func() { l.passed += len(p.data) })
	}
}

func (l *Link) stalled() bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.frozen
}
