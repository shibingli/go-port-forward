// Package app is the composition root: it loads configuration, wires logging,
// storage, access control, forwarding, firewall, GC, and the management server.
// It owns process lifecycle and performs no business validation itself.
// Package app 是组合根：加载配置，装配日志、存储、访问控制、转发、防火墙、GC 与管理服务。
// 它拥有进程生命周期，本身不执行业务校验。
package app

import (
	"context"
	"errors"
	"path/filepath"
	"time"

	"github.com/shibingli/ydx/errs"
	"github.com/shibingli/ydx/gc"
	"github.com/shibingli/ydx/log"

	"github.com/shibingli/go-port-forward/internal/access"
	"github.com/shibingli/go-port-forward/internal/config"
	"github.com/shibingli/go-port-forward/internal/firewall"
	"github.com/shibingli/go-port-forward/internal/forward"
	"github.com/shibingli/go-port-forward/internal/logging"
	remotecontrol "github.com/shibingli/go-port-forward/internal/remote"
	"github.com/shibingli/go-port-forward/internal/storage"
	"github.com/shibingli/go-port-forward/internal/web"
)

// App owns the wired application lifecycle.
// App 拥有已装配的应用生命周期。
type App struct {
	// configPath is the explicit config path, empty for the executable directory. | configPath 是显式配置路径，空表示可执行文件目录。
	configPath string
	// cfg is the loaded configuration. | cfg 是已加载配置。
	cfg *config.AppConfig
	// logger is the structured logger and rotating sink. | logger 是结构化日志器与滚动写入器。
	logger *logging.Logger
	// store is the embedded rule database. | store 是嵌入式规则数据库。
	store storage.Store
	// accessService owns access rules and evaluation. | accessService 拥有访问规则与求值。
	accessService *access.Service
	// manager owns forwarding rules. | manager 拥有转发规则。
	manager *forward.Manager
	// remote owns host inventory and live SSH/VNC sessions. | remote 拥有主机清单与活动 SSH/VNC 会话。
	remote *remotecontrol.Service
	// server is the management HTTP server. | server 是管理 HTTP 服务。
	server *web.Server
	// gcScheduler is the optional ydx/gc scheduler. | gcScheduler 是可选 ydx/gc 调度器。
	gcScheduler *gc.Scheduler
}

// New builds an application with the given config path.
// New 使用给定配置路径构建应用。
func New(configPath string) *App {
	return &App{configPath: configPath}
}

// Start loads configuration and starts every subsystem.
// Start 加载配置并启动所有子系统。
func (a *App) Start(ctx context.Context) error {
	cfg, err := config.Load(a.configPath)
	if err != nil {
		return err
	}
	cfg.Storage.Path = resolvePath(cfg.BaseDir, cfg.Storage.Path)
	cfg.Log.Path = resolvePath(cfg.BaseDir, cfg.Log.Path)
	cfg.Security.GeoFiles = resolvePaths(cfg.BaseDir, cfg.Security.GeoFiles)
	cfg.Security.SecretKeyFile = resolvePath(cfg.BaseDir, cfg.Security.SecretKeyFile)
	cfg.Remote.KnownHostsFile = resolvePath(cfg.BaseDir, cfg.Remote.KnownHostsFile)
	cfg.Forward.BaseDir = cfg.BaseDir
	cfg.Forward.SecretKeyFile = cfg.Security.SecretKeyFile
	a.cfg = cfg

	logger, err := logging.New(cfg.Log)
	if err != nil {
		return err
	}
	a.logger = logger
	logger.Log.Info("application starting | 应用正在启动",
		log.Str("config_dir", cfg.BaseDir),
	)

	store, err := storage.Open(cfg.Storage.Path, logger.Log)
	if err != nil {
		_ = logger.Close()
		return err
	}
	a.store = store

	controller, err := access.New(access.Options{
		Enabled:        cfg.Security.Enabled,
		DefaultAction:  cfg.Security.DefaultAction,
		GeoFiles:       cfg.Security.GeoFiles,
		TrustedProxies: cfg.Security.TrustedProxies,
		Logger:         logger.Log,
	})
	if err != nil {
		_ = store.Close()
		_ = logger.Close()
		return err
	}
	accessService, err := access.NewService(ctx, store, controller, logger.Log)
	if err != nil {
		_ = store.Close()
		_ = logger.Close()
		return err
	}
	a.accessService = accessService

	manager, err := forward.NewManager(ctx, store, cfg.Forward, controller, logger.Log)
	if err != nil {
		_ = store.Close()
		_ = logger.Close()
		return err
	}
	a.manager = manager

	remoteService, remoteErr := remotecontrol.New(ctx, store, cfg.Remote, cfg.Security.SecretKeyFile, logger.Log)
	if remoteErr != nil {
		// Remote control is optional; forwarding must keep working without it. |
		// 远程主机控制是可选能力；缺失时转发主链路必须继续工作。
		logger.Log.Warn("remote host control disabled | 远程主机控制已禁用", log.Err(remoteErr))
	} else {
		a.remote = remoteService
	}

	server := web.New(cfg.Web, cfg.Security.ApplyToManagement, manager, accessService, firewall.New(), logger.Log)
	if a.remote != nil {
		server.SetRemote(a.remote)
	}
	if err := server.Start(); err != nil {
		if a.remote != nil {
			_ = a.remote.Shutdown(context.Background())
		}
		_ = manager.Shutdown(context.Background())
		_ = store.Close()
		_ = logger.Close()
		return err
	}
	a.server = server

	if cfg.GC.Enabled {
		if err := a.startGC(cfg); err != nil {
			logger.Log.Warn("GC scheduler disabled | GC 调度器已禁用", log.Err(err))
		}
	}
	return nil
}

// startGC builds and starts the ydx/gc scheduler.
// startGC 构建并启动 ydx/gc 调度器。
func (a *App) startGC(cfg *config.AppConfig) error {
	strategy, err := config.NormalizeGCStrategy(cfg.GC.Strategy)
	if err != nil {
		return err
	}
	if strategy == "off" {
		// Presets may disable scheduling; never override that with gc.enabled.
		// 预设可能禁用调度；绝不能用 gc.enabled 覆盖。
		return nil
	}
	options, err := gc.Preset(strategy)
	if err != nil {
		return err
	}
	options.Logger = a.logger.Log
	options.Enabled = options.Enabled && cfg.GC.Enabled
	if cfg.GC.IntervalSeconds > 0 {
		options.Interval = time.Duration(cfg.GC.IntervalSeconds) * time.Second
		if options.MaxInterval < options.Interval {
			options.MaxInterval = options.Interval
		}
	}
	if cfg.GC.MemoryThresholdMB > 0 {
		options.MinHeap = uint64(cfg.GC.MemoryThresholdMB) << 20
	}
	scheduler, err := gc.New(options)
	if err != nil {
		return err
	}
	scheduler.Start()
	a.gcScheduler = scheduler
	return nil
}

// Stop shuts down subsystems in reverse startup order.
// Stop 按启动的逆序关闭子系统。
func (a *App) Stop(ctx context.Context) error {
	var errsList []error
	if a.server != nil {
		if err := a.server.Shutdown(ctx); err != nil {
			errsList = append(errsList, err)
		}
	}
	if a.remote != nil {
		if err := a.remote.Shutdown(ctx); err != nil {
			errsList = append(errsList, err)
		}
	}
	if a.manager != nil {
		if err := a.manager.Shutdown(ctx); err != nil {
			errsList = append(errsList, err)
		}
	}
	if a.gcScheduler != nil {
		if err := a.gcScheduler.Stop(ctx); err != nil {
			errsList = append(errsList, err)
		}
	}
	if a.store != nil {
		if err := a.store.Close(); err != nil {
			errsList = append(errsList, err)
		}
	}
	if a.logger != nil {
		if err := a.logger.Close(); err != nil {
			errsList = append(errsList, err)
		}
	}
	return errors.Join(errsList...)
}

// HealthCheck reports whether the application is ready.
// HealthCheck 报告应用是否就绪。
func (a *App) HealthCheck(ctx context.Context) error {
	if a.manager == nil {
		return errs.New("application is not started | 应用未启动")
	}
	return a.manager.Health(ctx)
}

// resolvePath resolves a path relative to base.
// resolvePath 相对于 base 解析路径。
func resolvePath(base, value string) string {
	if value == "" || filepath.IsAbs(value) {
		return value
	}
	return filepath.Join(base, value)
}

// resolvePaths resolves every path relative to base.
// resolvePaths 相对于 base 解析每个路径。
func resolvePaths(base string, values []string) []string {
	if len(values) == 0 {
		return nil
	}
	resolved := make([]string, len(values))
	for index, value := range values {
		resolved[index] = resolvePath(base, value)
	}
	return resolved
}
