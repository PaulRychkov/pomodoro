package logger

import (
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
	"sync"
	"time"

	"go.uber.org/zap"
	"go.uber.org/zap/zapcore"
)

const filesKept = 14

func New(level string) *zap.Logger {
	return build(level, zapcore.AddSync(os.Stdout))
}

func NewWithFile(level, dir, prefix string) (*zap.Logger, func(), error) {
	var sinks []zapcore.WriteSyncer
	if _, err := os.Stdout.Stat(); err == nil {
		sinks = append(sinks, zapcore.AddSync(os.Stdout))
	}
	closeFile := func() {}
	file, err := NewDailyFile(dir, prefix, filesKept, time.Now)
	if err == nil {
		sinks = append(sinks, file)
		closeFile = func() { _ = file.Close() }
	}
	if len(sinks) == 0 {
		sinks = append(sinks, zapcore.AddSync(io.Discard))
	}
	return build(level, zapcore.NewMultiWriteSyncer(sinks...)), closeFile, err
}

func build(level string, out zapcore.WriteSyncer) *zap.Logger {
	var lvl zapcore.Level
	switch level {
	case "debug":
		lvl = zapcore.DebugLevel
	case "warn":
		lvl = zapcore.WarnLevel
	case "error":
		lvl = zapcore.ErrorLevel
	default:
		lvl = zapcore.InfoLevel
	}

	encoderConfig := zapcore.EncoderConfig{
		TimeKey:        "timestamp",
		LevelKey:       "level",
		NameKey:        "logger",
		CallerKey:      "caller",
		FunctionKey:    zapcore.OmitKey,
		MessageKey:     "message",
		StacktraceKey:  "stacktrace",
		LineEnding:     zapcore.DefaultLineEnding,
		EncodeLevel:    zapcore.LowercaseLevelEncoder,
		EncodeTime:     zapcore.ISO8601TimeEncoder,
		EncodeDuration: zapcore.SecondsDurationEncoder,
		EncodeCaller:   zapcore.ShortCallerEncoder,
	}

	core := zapcore.NewCore(zapcore.NewJSONEncoder(encoderConfig), out, zap.NewAtomicLevelAt(lvl))

	return zap.New(core, zap.AddCaller(), zap.AddStacktrace(zapcore.ErrorLevel)).
		With(zap.String("service", "pomodoro"))
}

type DailyFile struct {
	mu     sync.Mutex
	dir    string
	prefix string
	keep   int
	now    func() time.Time
	day    string
	f      *os.File
}

func NewDailyFile(dir, prefix string, keep int, now func() time.Time) (*DailyFile, error) {
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return nil, fmt.Errorf("log dir: %w", err)
	}
	return &DailyFile{dir: dir, prefix: prefix, keep: keep, now: now}, nil
}

func (d *DailyFile) Write(p []byte) (int, error) {
	d.mu.Lock()
	defer d.mu.Unlock()
	day := d.now().Format("20060102")
	if d.f == nil || day != d.day {
		if err := d.open(day); err != nil {
			return 0, err
		}
	}
	return d.f.Write(p)
}

func (d *DailyFile) Sync() error {
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.f == nil {
		return nil
	}
	return d.f.Sync()
}

func (d *DailyFile) Close() error {
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.f == nil {
		return nil
	}
	err := d.f.Close()
	d.f = nil
	return err
}

func (d *DailyFile) open(day string) error {
	if d.f != nil {
		_ = d.f.Close()
		d.f = nil
	}
	f, err := os.OpenFile(filepath.Join(d.dir, d.prefix+"-"+day+".log"), os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o644)
	if err != nil {
		return fmt.Errorf("open log file: %w", err)
	}
	d.f, d.day = f, day
	d.prune()
	return nil
}

func (d *DailyFile) prune() {
	matches, err := filepath.Glob(filepath.Join(d.dir, d.prefix+"-*.log"))
	if err != nil || len(matches) <= d.keep {
		return
	}
	sort.Strings(matches)
	for _, m := range matches[:len(matches)-d.keep] {
		_ = os.Remove(m)
	}
}
