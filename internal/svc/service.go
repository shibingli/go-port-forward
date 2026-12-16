// Package svc wraps kardianos/service for cross-platform service management.
// It does not own application logic or configuration.
// Package svc 封装 kardianos/service 以实现跨平台服务管理。
// 它不拥有应用逻辑或配置。
package svc

import (
	"context"
	"time"

	"github.com/kardianos/service"
	"github.com/shibingli/ydx/errs"
	"github.com/shibingli/ydx/log"
)

// ErrService indicates service manager failure.
// ErrService 表示服务管理器失败。
var ErrService = errs.New("service operation failed | 服务操作失败")

// Config is the system service configuration.
// Config 是系统服务配置。
type Config struct {
	// Name is the stable service name. | Name 是稳定服务名。
	Name string
	// DisplayName is the user-visible service name. | DisplayName 是用户可见服务名。
	DisplayName string
	// Description is the service description. | Description 是服务描述。
	Description string
	// Executable is the binary path; empty uses the current executable. | Executable 是二进制路径；空表示当前可执行文件。
	Executable string
	// Arguments are fixed command-line arguments used when the service starts.
	// Arguments 是服务启动时使用的固定命令行参数。
	Arguments []string
	// WorkingDirectory is the service process working directory.
	// WorkingDirectory 是服务进程工作目录。
	WorkingDirectory string
}

// Runner is the application lifecycle callback.
// Runner 是应用生命周期回调。
type Runner interface {
	// Start starts the application and returns immediately after listeners are bound. | Start 启动应用并在监听器绑定后返回。
	Start() error
	// Stop shuts the application down. | Stop 关闭应用。
	Stop() error
}

// program adapts a Runner to kardianos/service.
// program 把 Runner 适配到 kardianos/service。
type program struct {
	// runner is the application lifecycle. | runner 是应用生命周期。
	runner Runner
	// logger records lifecycle errors. | logger 记录生命周期错误。
	logger *log.Logger
}

// Start implements service.Interface.
// Start 实现 service.Interface。
func (p *program) Start(service.Service) error {
	go func() {
		if err := p.runner.Start(); err != nil && p.logger != nil {
			p.logger.Error("service start failed | 服务启动失败", log.Err(err))
		}
	}()
	return nil
}

// Stop implements service.Interface.
// Stop 实现 service.Interface。
func (p *program) Stop(service.Service) error {
	return p.runner.Stop()
}

// Install installs the binary as a system service.
// Install 把二进制安装为系统服务。
func Install(config Config) error {
	manager, err := build(config, nil, nil)
	if err != nil {
		return err
	}
	if err := manager.Install(); err != nil {
		return errs.Wrap(err, ErrService)
	}
	return nil
}

// Uninstall removes the system service registration.
// Uninstall 移除系统服务注册。
func Uninstall(config Config) error {
	manager, err := build(config, nil, nil)
	if err != nil {
		return err
	}
	if err := manager.Uninstall(); err != nil {
		return errs.Wrap(err, ErrService)
	}
	return nil
}

// Run hands control to the service manager.
// Run 把控制权交给服务管理器。
func Run(config Config, runner Runner, logger *log.Logger) error {
	manager, err := build(config, runner, logger)
	if err != nil {
		return err
	}
	if err := manager.Run(); err != nil {
		return errs.Wrap(err, ErrService)
	}
	return nil
}

// build constructs the kardianos service handle.
// build 构造 kardianos 服务句柄。
func build(config Config, runner Runner, logger *log.Logger) (service.Service, error) {
	program := &program{runner: runner, logger: logger}
	serviceConfig := &service.Config{
		Name:             config.Name,
		DisplayName:      config.DisplayName,
		Description:      config.Description,
		Executable:       config.Executable,
		Arguments:        append([]string(nil), config.Arguments...),
		WorkingDirectory: config.WorkingDirectory,
	}
	manager, err := service.New(program, serviceConfig)
	if err != nil {
		return nil, errs.Wrap(err, ErrService)
	}
	return manager, nil
}

// ShutdownContext returns the standard service shutdown context.
// ShutdownContext 返回标准服务关闭上下文。
func ShutdownContext() (context.Context, context.CancelFunc) {
	return context.WithTimeout(context.Background(), 15*time.Second)
}
