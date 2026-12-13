package main

import (
	"strings"
	"testing"
)

func menuText(v trayView) string {
	var out []string
	for _, item := range trayMenu(v) {
		text := item.text
		if item.checked {
			text += "+"
		}
		out = append(out, text)
	}
	return strings.Join(out, "|")
}

func TestTrayMenu(t *testing.T) {
	for _, tc := range []struct {
		name string
		view trayView
		want string
	}{
		{"starting", trayView{}, "Открыть||Помидоры включены+||Выключить полностью"},
		{"idle", trayView{ready: true, plaque: true}, "Открыть||Показывать плашку отдыха+|Помидоры включены+||Выключить полностью"},
		{"focus", trayView{ready: true, session: true, focus: true}, "Открыть||Пауза|Остановить|Показывать плашку отдыха|Помидоры включены+||Выключить полностью"},
		{"paused", trayView{ready: true, session: true, focus: true, paused: true}, "Открыть||Продолжить|Остановить|Показывать плашку отдыха|Помидоры включены+||Выключить полностью"},
		{"break", trayView{ready: true, session: true}, "Открыть||Остановить|Показывать плашку отдыха|Помидоры включены+||Выключить полностью"},
		{"off", trayView{ready: true, disabled: true, plaque: true}, "Открыть||Помидоры включены||Выключить полностью"},
	} {
		if got := menuText(tc.view); got != tc.want {
			t.Errorf("%s: %s, want %s", tc.name, got, tc.want)
		}
	}
}
