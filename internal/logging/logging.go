// Package logging initializes the ydx/log structured logger and its rotating file writer.
// It does not create business loggers or own request-scoped fields.
// Package logging 初始化 ydx/log 结构化日志器及其滚动文件写入器。
// 它不创建业务日志器，也不持有请求级字段。
package logging

import (
	"io"
	"os"

	"github.com/shibingli/ydx/errs"
	"github.com/shibingli/ydx/log"
	"gopkg.in/natefinch/lumberjack.v2"

	"github.com/shibingli/go-port-forward/internal/config"
)

// ErrInit indicates logger initialization failure.
// ErrInit 表示日志器初始化失败。
var ErrInit = errs.New("initialize logger failed | 初始化日志器失败")

// Logger owns the structured logger and the rotating file sink.
// Logger 持有结构化日志器与滚动文件写入器。
type Logger struct {
	// Log is the structured logger used across the application. | Log 是全应用使用的结构化日志器。
	Log *log.Logger
	// rotator is the rotating file writer. | rotator 是滚动文件写入器。
	rotator *lumberjack.Logger
}

// New builds the application logger from configuration.
// New 依据配置构建应用日志器。
func New(cfg config.LogConfig) (*Logger, error) {
	level, err := log.ParseLevel(cfg.Level)
	if err != nil {
		return nil, errs.WrapDetail(err, ErrInit, "parse log level %q | 解析日志级别 %q 失败", cfg.Level, cfg.Level)
	}
	rotator := &lumberjack.Logger{
		Filename:   cfg.Path,
		MaxSize:    cfg.MaxSizeMB,
		MaxBackups: cfg.MaxBackups,
		MaxAge:     cfg.MaxAgeDays,
		Compress:   cfg.Compress,
		LocalTime:  false,
	}
	var writer io.Writer = rotator
	if cfg.Console {
		writer = io.MultiWriter(rotator, os.Stdout)
	}
	l := log.New(log.Options{
		Writer:  writer,
		Service: "go-port-forward",
		Level:   level,
		Caller:  true,
		Format:  "json",
	})
	// Router and middleware packages fall back to the default logger for wiring events. |
	// 路由与中间件包在装配事件中回退到默认日志器。
	log.SetDefault(l)
	return &Logger{Log: l, rotator: rotator}, nil
}

// Sync flushes buffered log records and the file sink.
// Sync 刷新缓冲日志记录与文件写入器。
func (l *Logger) Sync() error {
	if l == nil {
		return nil
	}
	return l.Log.Sync()
}

// Close flushes and closes the rotating file sink.
// Close 刷新并关闭滚动文件写入器。
func (l *Logger) Close() error {
	if l == nil {
		return nil
	}
	var err error
	if syncErr := l.Log.Sync(); syncErr != nil {
		err = syncErr
	}
	if closeErr := l.rotator.Close(); closeErr != nil {
		err = errs.Wrap(closeErr, ErrInit)
	}
	return err
}
