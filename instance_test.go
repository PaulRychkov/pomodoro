package main

import (
	"os"
	"testing"
	"time"
)

func TestWhichLaunchIsRedundant(t *testing.T) {
	cases := []struct {
		name             string
		args             []string
		running, stopped bool
		want             bool
	}{
		{"user opens the app", nil, false, false, false},
		{"user opens it again: the running window is shown", nil, true, false, false},
		{"user opens it after a full exit", nil, false, true, false},
		{"keep-alive with the app running", []string{argKeepAlive}, true, false, true},
		{"keep-alive after a crash", []string{argKeepAlive}, false, false, false},
		{"keep-alive after a full exit", []string{argKeepAlive}, false, true, true},
		{"login after a full exit", []string{argLogin}, false, true, true},
		{"login as usual", []string{argLogin}, false, false, false},
		{"exit with the app running", []string{argExit}, true, false, false},
		{"exit with nothing to stop", []string{argExit}, false, false, true},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if got := parseLaunchArgs(c.args).redundant(c.running, c.stopped); got != c.want {
				t.Fatalf("got %v, want %v", got, c.want)
			}
		})
	}
}

func TestKeepAliveStartsHidden(t *testing.T) {
	l := parseLaunchArgs([]string{argKeepAlive})
	if !l.quiet() || !l.closed || l.byUser() {
		t.Fatalf("%+v", l)
	}
	if login := parseLaunchArgs([]string{argLogin}); login.quiet() || login.closed || login.byUser() {
		t.Fatalf("%+v", login)
	}
	if plain := parseLaunchArgs(nil); plain.quiet() || plain.closed || !plain.byUser() {
		t.Fatalf("%+v", plain)
	}
}

func TestStoppedMark(t *testing.T) {
	t.Setenv("APPDATA", t.TempDir())
	if stoppedByUser() {
		t.Fatal("fresh profile")
	}
	for _, stopped := range []bool{true, true, false, false} {
		if err := markStopped(stopped); err != nil {
			t.Fatal(err)
		}
		if stoppedByUser() != stopped {
			t.Fatalf("mark %v not kept", stopped)
		}
	}
}

func TestLeftMarkIsTakenOnce(t *testing.T) {
	t.Setenv("APPDATA", t.TempDir())
	if at := takeLeft(); !at.IsZero() {
		t.Fatalf("fresh profile: %v", at)
	}
	left := time.Now().Add(-time.Minute)
	if err := markLeft(left); err != nil {
		t.Fatal(err)
	}
	if at := takeLeft(); !at.Equal(left) {
		t.Fatalf("got %v, want %v", at, left)
	}
	if at := takeLeft(); !at.IsZero() {
		t.Fatalf("an old exit must not count for the next start: %v", at)
	}
	for _, broken := range []string{"", "yesterday", time.Now().Add(time.Hour).UTC().Format(time.RFC3339Nano)} {
		if err := os.WriteFile(appDataFile(leftMark), []byte(broken), 0o644); err != nil {
			t.Fatal(err)
		}
		if at := takeLeft(); !at.IsZero() {
			t.Fatalf("%q read as %v", broken, at)
		}
	}
}
