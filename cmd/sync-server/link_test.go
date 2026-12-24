package main

import (
	"testing"

	"go.uber.org/zap"

	"github.com/PaulRychkov/pomodoro/internal/link"
)

func TestTheLinkPortIsClosedUnlessAskedFor(t *testing.T) {
	hub, err := link.NewHub("", zap.NewNop())
	if err != nil {
		t.Fatal(err)
	}
	if linkServer("", hub, "key") != nil || linkServer("8087", hub, "") != nil {
		t.Fatal("the port is opened without a setting or a token")
	}
	for port, want := range map[string]string{"8087": ":8087", " 127.0.0.1:8087 ": "127.0.0.1:8087"} {
		if got := linkServer(port, hub, "key"); got == nil || got.Addr != want {
			t.Fatalf("%q: %+v", port, got)
		}
	}
}
