package main

import (
	"go.uber.org/zap"

	"github.com/PaulRychkov/pomodoro/internal/engine"
)

const (
	trayOpen = iota + 100
	trayPause
	trayStop
	trayPlaque
	trayPomodoros
	trayExit
)

type trayItem struct {
	id      int
	text    string
	checked bool
}

type trayView struct {
	ready    bool
	focus    bool
	paused   bool
	session  bool
	plaque   bool
	disabled bool
}

func trayMenu(v trayView) []trayItem {
	items := []trayItem{{id: trayOpen, text: "Открыть"}, {}}
	if v.ready && !v.disabled {
		if v.focus {
			text := "Пауза"
			if v.paused {
				text = "Продолжить"
			}
			items = append(items, trayItem{id: trayPause, text: text})
		}
		if v.session {
			items = append(items, trayItem{id: trayStop, text: "Остановить"})
		}
		items = append(items, trayItem{id: trayPlaque, text: "Показывать плашку отдыха", checked: v.plaque})
	}
	return append(items,
		trayItem{id: trayPomodoros, text: "Помидоры включены", checked: !v.disabled},
		trayItem{}, trayItem{id: trayExit, text: "Выключить полностью"})
}

func (a *App) trayItems() []trayItem {
	v := trayView{disabled: a.lifecycle.get().CollectOnly}
	if a.backend() == nil {
		st := a.engine.Snapshot()
		v.ready = true
		v.session = st.SessionID != nil
		v.focus = v.session && st.Phase == engine.PhaseFocus
		v.paused = st.Paused
		v.plaque = a.engine.Settings().Activity.ShowsPlaque()
	}
	return trayMenu(v)
}

func (a *App) trayCommand(id int) {
	var err error
	switch id {
	case trayOpen:
		a.OpenWindow()
	case trayPause:
		err = a.togglePause()
	case trayStop:
		a.stopSession("остановка помидора из области уведомлений")
	case trayPlaque:
		if err = a.backend(); err == nil {
			_, err = a.setPlaque(!a.engine.Settings().Activity.ShowsPlaque())
		}
	case trayPomodoros:
		if a.lifecycle.get().CollectOnly {
			a.turnOnPomodoros("включены в области уведомлений")
		} else {
			err = a.TurnOffPomodoros()
		}
	case trayExit:
		a.Exit()
	}
	if err != nil {
		a.log.Warn("команда из области уведомлений", zap.Int("id", id), zap.Error(err))
	}
}

func (a *App) togglePause() error {
	if err := a.backend(); err != nil {
		return err
	}
	if a.engine.Snapshot().Paused {
		_, err := a.Resume()
		return err
	}
	_, err := a.Pause()
	return err
}
