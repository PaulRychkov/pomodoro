package main

import (
	"context"
	"time"

	"github.com/wailsapp/wails/v2/pkg/options"
	"github.com/wailsapp/wails/v2/pkg/runtime"
	"go.uber.org/zap"
)

func (a *App) beforeClose(context.Context) bool {
	if a.exiting.Load() {
		return false
	}
	if a.lifecycle.get().SelfRestore {
		go a.CloseWindow()
	} else {
		go a.AskClose()
	}
	return true
}

func (a *App) CloseWindow() {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.mode != modeMain || a.closed {
		return
	}
	a.keepMainPlacementLocked()
	a.mainPlacement.minimised = false
	a.hideMainLocked()
	a.fillScreenLocked()
}

func (a *App) hideMainLocked() {
	a.closed = true
	a.window(hideWindow)
	a.log.Info("окно: закрыто, приложение работает в фоне", zap.String("from", a.mode))
	a.switchLocked(modeMain)
}

func (a *App) OpenWindow() {
	a.turnOnPomodoros("приложение открыто")
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.mode == modeMain {
		a.keepMainPlacementLocked()
	}
	p := a.mainPlacement
	p.minimised = false
	a.showMainLocked(p, !p.valid, false)
	a.window(activateWindow)
}

func (a *App) Exit() {
	a.captureMain()
	a.stopSession("остановка помидора при выходе")
	a.quit("выход по команде пользователя")
}

func (a *App) leave() {
	a.captureMain()
	if err := markLeft(time.Now()); err != nil {
		a.log.Warn("отметка о времени выхода", zap.Error(err))
	}
	a.quit("выход по команде извне, помидор продолжится после запуска")
}

func (a *App) quit(why string) {
	if err := markStopped(true); err != nil {
		a.log.Warn("отметка об остановке", zap.Error(err))
	}
	a.log.Info(why)
	a.exiting.Store(true)
	runtime.Quit(a.ctx)
}

func (a *App) secondLaunch(data options.SecondInstanceData) {
	launch := parseLaunchArgs(data.Args)
	go func() {
		<-a.started
		if launch.exit {
			a.leave()
			return
		}
		if launch.login {
			return
		}
		select {
		case <-a.pageShown:
		case <-time.After(firstShowWait):
			a.log.Warn("повторный запуск: страница ещё не загрузилась, окно показываю без неё")
		}
		a.log.Info("повторный запуск, показываю окно")
		a.OpenWindow()
	}()
}

func (a *App) windowClosed() bool {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.closed
}

func (a *App) keepMainPlacementLocked() {
	if a.closed || !windowShown() {
		return
	}
	a.mainPlacement = savePlacement()
	a.rememberMainLocked(a.mainPlacement)
}
