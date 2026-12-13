//go:build !windows

package main

import (
	"errors"
	"time"
)

var errUnsupported = errors.New("not supported on this platform")

func relaunchSelf(int, bool) error { return errUnsupported }

func waitProcessExit(int, time.Duration) bool { return true }

func requestMinidump(string) error { return errUnsupported }

func runDumperIfAsked([]string) bool { return false }
