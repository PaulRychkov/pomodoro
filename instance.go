package main

import (
	"fmt"
	"os"
	"path/filepath"
)

const stoppedMark = "stopped"

func instanceID(port int) string {
	return fmt.Sprintf("activization-pomodoro-%d", port)
}

func (l launchArgs) redundant(running, stopped bool) bool {
	switch {
	case l.exit:
		return !running
	case l.keepAlive:
		return running || stopped
	case l.login:
		return stopped
	default:
		return false
	}
}

func (l launchArgs) byUser() bool {
	return !l.exit && !l.keepAlive && !l.login && l.afterPID == 0
}

func (l launchArgs) quiet() bool {
	return l.keepAlive || l.afterPID > 0
}

func appDataFile(name string) string {
	prefs := windowPrefsPath()
	if prefs == "" {
		return ""
	}
	return filepath.Join(filepath.Dir(prefs), name)
}

func stoppedByUser() bool {
	path := appDataFile(stoppedMark)
	if path == "" {
		return false
	}
	_, err := os.Stat(path)
	return err == nil
}

func markStopped(stopped bool) error {
	path := appDataFile(stoppedMark)
	if path == "" {
		return nil
	}
	if !stopped {
		if err := os.Remove(path); err != nil && !os.IsNotExist(err) {
			return fmt.Errorf("remove the stopped mark: %w", err)
		}
		return nil
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return fmt.Errorf("directory of the stopped mark: %w", err)
	}
	if err := os.WriteFile(path, nil, 0o644); err != nil {
		return fmt.Errorf("write the stopped mark: %w", err)
	}
	return nil
}
