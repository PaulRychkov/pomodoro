//go:build !windows

package widget

import (
	"time"

	"go.uber.org/zap"
)

type Window struct{}

func New(*zap.Logger, Spots, Handlers) *Window { return &Window{} }

func (w *Window) Run() {}

func (w *Window) Show(View) {}

func (w *Window) Snapshot() Snapshot { return Snapshot{Elements: []Spot{}} }

func (w *Window) Responds(time.Duration) bool { return true }

func (w *Window) Busy() (string, time.Duration) { return "", 0 }

func (w *Window) Close() {}
