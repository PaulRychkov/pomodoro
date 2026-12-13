package main

import (
	"fmt"
	"strconv"
	"strings"
	"time"
)

type hangAction int

const (
	hangNone hangAction = iota
	hangReport
	hangReload
	hangRestart
)

const (
	healthTick       = 3 * time.Second
	healthProbeMs    = 2000
	healthPingEvery  = 15 * time.Second
	healthSleepGap   = 30 * time.Second
	healthPingEvent  = "app:ping"
	restartWindow    = time.Hour
	restartLimit     = 3
	argAfterPID      = "--after-pid="
	argRestartCount  = "--restart-count="
	argWindowClosed  = "--window-closed"
	argKeepAlive     = "--keep-alive"
	argExit          = "--exit"
	argLogin         = "--login"
	waitOldProcess   = 30 * time.Second
	waitPortReleased = 30 * time.Second
)

type hangPolicy struct {
	reportAfter  time.Duration
	restartAfter time.Duration
	pongTimeout  time.Duration
	reloadGrace  time.Duration

	hungSince  time.Time
	reported   bool
	reloadedAt time.Time
}

func newHangPolicy() *hangPolicy {
	return &hangPolicy{
		reportAfter:  15 * time.Second,
		restartAfter: 60 * time.Second,
		pongTimeout:  75 * time.Second,
		reloadGrace:  75 * time.Second,
	}
}

func (p *hangPolicy) reset() {
	p.hungSince = time.Time{}
	p.reported = false
	p.reloadedAt = time.Time{}
}

func (p *hangPolicy) ui(now time.Time, responsive bool) hangAction {
	if responsive {
		p.hungSince = time.Time{}
		p.reported = false
		return hangNone
	}
	if p.hungSince.IsZero() {
		p.hungSince = now
		return hangNone
	}
	hung := now.Sub(p.hungSince)
	if hung >= p.restartAfter {
		return hangRestart
	}
	if hung >= p.reportAfter && !p.reported {
		p.reported = true
		return hangReport
	}
	return hangNone
}

func (p *hangPolicy) page(now, lastPong time.Time) hangAction {
	if lastPong.IsZero() || now.Sub(lastPong) < p.pongTimeout {
		p.reloadedAt = time.Time{}
		return hangNone
	}
	if p.reloadedAt.IsZero() {
		p.reloadedAt = now
		return hangReload
	}
	if now.Sub(p.reloadedAt) >= p.reloadGrace {
		return hangRestart
	}
	return hangNone
}

func nextRestart(count int, uptime time.Duration) (int, bool) {
	if uptime >= restartWindow {
		return 1, true
	}
	if count >= restartLimit {
		return count, false
	}
	return count + 1, true
}

type launchArgs struct {
	afterPID  int
	restarts  int
	closed    bool
	keepAlive bool
	exit      bool
	login     bool
	oldExited bool
}

func parseLaunchArgs(args []string) launchArgs {
	var out launchArgs
	for _, a := range args {
		switch {
		case strings.HasPrefix(a, argAfterPID):
			out.afterPID, _ = strconv.Atoi(strings.TrimPrefix(a, argAfterPID))
		case strings.HasPrefix(a, argRestartCount):
			out.restarts, _ = strconv.Atoi(strings.TrimPrefix(a, argRestartCount))
		case a == argWindowClosed:
			out.closed = true
		case a == argKeepAlive:
			out.keepAlive, out.closed = true, true
		case a == argExit:
			out.exit = true
		case a == argLogin:
			out.login = true
		}
	}
	return out
}

func relaunchArgs(pid, restarts int, closed bool) []string {
	args := []string{fmt.Sprintf("%s%d", argAfterPID, pid), fmt.Sprintf("%s%d", argRestartCount, restarts)}
	if closed {
		args = append(args, argWindowClosed)
	}
	return args
}
