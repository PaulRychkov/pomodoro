package main

import (
	"embed"
	"fmt"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"runtime/debug"
	"strings"
	"time"

	"github.com/wailsapp/wails/v2"
	wailslogger "github.com/wailsapp/wails/v2/pkg/logger"
	"github.com/wailsapp/wails/v2/pkg/options"
	"github.com/wailsapp/wails/v2/pkg/options/assetserver"
	"github.com/wailsapp/wails/v2/pkg/options/windows"
	"go.uber.org/zap"

	"github.com/PaulRychkov/pomodoro/internal/config"
	"github.com/PaulRychkov/pomodoro/internal/logger"
	"github.com/PaulRychkov/pomodoro/internal/sound"
)

//go:embed all:frontend/dist
var assets embed.FS

func main() {
	cfg, err := config.Load()
	if err != nil {
		fmt.Fprintln(os.Stderr, "config:", err)
		os.Exit(1)
	}
	launch := parseLaunchArgs(os.Args[1:])
	life := openLifecycle(appDataFile(lifecycleFile))
	if launch.login && life.get().CollectOnly {
		launch.keepAlive, launch.closed = true, true
	}
	if launch.afterPID > 0 {
		launch.oldExited = waitProcessExit(launch.afterPID, waitOldProcess)
	}
	if launch.redundant(claimInstance(instanceID(cfg.HTTPPort)), stoppedByUser()) {
		return
	}
	if cfg.LogDir == "" {
		cfg.LogDir = defaultLogDir()
	}
	log, closeLog, logErr := logger.NewWithFile(cfg.LogLevel, cfg.LogDir, "pomodoro")
	defer func() {
		_ = log.Sync()
		closeLog()
	}()
	if logErr != nil {
		log.Warn("журнал в файл недоступен", zap.Error(logErr))
	}
	captureCrashes(cfg.LogDir, log)

	if launch.afterPID > 0 {
		free := waitPortFree(cfg.HTTPPort, waitPortReleased)
		log.Info("перезапуск после зависания", zap.Int("old_pid", launch.afterPID), zap.Bool("old_exited", launch.oldExited),
			zap.Bool("port_free", free), zap.Int("restart", launch.restarts))
	}
	if launch.byUser() {
		allowForeground()
		if err := markStopped(false); err != nil {
			log.Warn("отметка об остановке", zap.Error(err))
		}
		if _, err := life.update(func(l *Lifecycle) { l.CollectOnly = false }); err != nil {
			log.Warn("включение помидоров", zap.Error(err))
		}
	}
	if err := runAheadOfLoad(); err != nil {
		log.Warn("приоритет процесса", zap.Error(err))
	}
	log.Info("start", zap.Int("pid", os.Getpid()), zap.String("log_dir", cfg.LogDir), zap.Strings("args", os.Args[1:]))

	awaitWebViewProfile(instanceID(cfg.HTTPPort), func(waited time.Duration, free bool) {
		log.Warn("WebView2 прошлого запуска ещё держал профиль", zap.Duration("waited", waited), zap.Bool("free", free))
	})
	app := NewApp(cfg, log, launch, life)

	err = wails.Run(&options.App{
		Title:       "Pomodoro",
		Width:       mainDefaultW,
		Height:      mainDefaultH,
		MinWidth:    mainMinW,
		MinHeight:   mainMinH,
		Frameless:   true,
		StartHidden: launch.quiet(),
		AssetServer: &assetserver.Options{
			Assets:     assets,
			Middleware: app.page.middleware,
			Handler:    &soundHandler{app: app},
		},
		BackgroundColour: &options.RGBA{R: 0xF8, G: 0xFA, B: 0xFC, A: 0xFF},
		OnStartup:        app.startup,
		OnDomReady:       app.domReady,
		OnBeforeClose:    app.beforeClose,
		OnShutdown:       app.onShutdown,
		SingleInstanceLock: &options.SingleInstanceLock{
			UniqueId:               instanceID(cfg.HTTPPort),
			OnSecondInstanceLaunch: app.secondLaunch,
		},
		Logger:             wailsLog{log: log.Named("wails")},
		LogLevel:           wailslogger.INFO,
		LogLevelProduction: wailslogger.WARNING,
		Bind:               []any{app},
		Windows: &windows.Options{
			BackdropType: windows.None,
			Theme:        windows.Light,
		},
	})
	if err != nil {
		log.Error("wails run failed", zap.Error(err))
	}
	log.Info("exit", zap.Int("pid", os.Getpid()))
}

func defaultLogDir() string {
	if exe, err := os.Executable(); err == nil {
		return filepath.Join(filepath.Dir(exe), "logs")
	}
	return "logs"
}

func captureCrashes(dir string, log *zap.Logger) {
	f, err := os.OpenFile(filepath.Join(dir, "crash.log"), os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o644)
	if err != nil {
		log.Warn("файл для отчётов о падении", zap.Error(err))
		return
	}
	defer func() { _ = f.Close() }()
	if err := debug.SetCrashOutput(f, debug.CrashOptions{}); err != nil {
		log.Warn("запись падений в файл", zap.Error(err))
	}
}

func waitPortFree(port int, timeout time.Duration) bool {
	deadline := time.Now().Add(timeout)
	for {
		ln, err := net.Listen("tcp", fmt.Sprintf(":%d", port))
		if err == nil {
			_ = ln.Close()
			return true
		}
		if time.Now().After(deadline) {
			return false
		}
		time.Sleep(500 * time.Millisecond)
	}
}

type wailsLog struct {
	log *zap.Logger
}

func (w wailsLog) Print(message string)   { w.log.Info(message) }
func (w wailsLog) Trace(message string)   { w.log.Debug(message) }
func (w wailsLog) Debug(message string)   { w.log.Debug(message) }
func (w wailsLog) Info(message string)    { w.log.Info(message) }
func (w wailsLog) Warning(message string) { w.log.Warn(message) }
func (w wailsLog) Error(message string)   { w.log.Error(message) }
func (w wailsLog) Fatal(message string)   { w.log.Error(message) }

type soundHandler struct {
	app *App
}

func (s *soundHandler) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	switch r.URL.Path {
	case "/sound/default":
		writeDefaultChime(w)
	case "/sound/custom":
		if s.app.backend() != nil {
			writeDefaultChime(w)
			return
		}
		settings := s.app.engine.Settings()
		if settings.SoundFile == nil || *settings.SoundFile == "" {
			writeDefaultChime(w)
			return
		}
		data, err := os.ReadFile(*settings.SoundFile)
		if err != nil {
			writeDefaultChime(w)
			return
		}
		w.Header().Set("Content-Type", soundMime(*settings.SoundFile))
		_, _ = w.Write(data)
	default:
		http.NotFound(w, r)
	}
}

func writeDefaultChime(w http.ResponseWriter) {
	w.Header().Set("Content-Type", "audio/wav")
	_, _ = w.Write(sound.DefaultChime())
}

func soundMime(path string) string {
	switch strings.ToLower(filepath.Ext(path)) {
	case ".mp3":
		return "audio/mpeg"
	case ".ogg":
		return "audio/ogg"
	default:
		return "audio/wav"
	}
}
