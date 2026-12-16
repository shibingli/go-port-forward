// Command go-port-forward runs the forwarding gateway and management server.
// It only parses flags and orchestrates process lifecycle.
// Command go-port-forward 运行转发网关与管理服务。
// 它只解析参数并编排进程生命周期。
package main

import (
	"context"
	"fmt"
	"os"
	"os/signal"
	"path/filepath"
	"syscall"

	"github.com/spf13/pflag"

	"github.com/shibingli/go-port-forward/internal/app"
	"github.com/shibingli/go-port-forward/internal/svc"
	"github.com/shibingli/go-port-forward/internal/version"
)

const (
	// serviceName is the stable service name. | serviceName 是稳定服务名。
	serviceName = "go-port-forward"
	// serviceDisplayName is the user-visible service name. | serviceDisplayName 是用户可见服务名。
	serviceDisplayName = "Go Port Forward"
	// serviceDescription is the service description. | serviceDescription 是服务描述。
	serviceDescription = "Cross-platform TCP/UDP/HTTP port forwarder with a web console | 跨平台 TCP/UDP/HTTP 端口转发网关（含 Web 控制台）"
)

// runner adapts app.App to the service lifecycle.
// runner 把 app.App 适配到服务生命周期。
type runner struct {
	// application is the wired application. | application 是已装配应用。
	application *app.App
}

// Start starts the application.
// Start 启动应用。
func (r *runner) Start() error {
	return r.application.Start(context.Background())
}

// Stop shuts the application down with the standard timeout.
// Stop 使用标准超时关闭应用。
func (r *runner) Stop() error {
	ctx, cancel := svc.ShutdownContext()
	defer cancel()
	return r.application.Stop(ctx)
}

// main parses flags and runs the requested mode.
// main 解析参数并运行请求的模式。
func main() {
	var (
		configPath  = pflag.String("config", "", "path to config.yaml (default: next to executable) | 配置文件路径（默认：可执行文件同目录）")
		serviceMode = pflag.String("service", "", "service command: install | uninstall | run | 服务命令：install | uninstall | run")
		showVersion = pflag.Bool("version", false, "print version and exit | 输出版本并退出")
	)
	pflag.Parse()

	if *showVersion {
		info := version.Current()
		fmt.Printf("%s %s (%s, %s %s)\n", serviceName, info.Version, info.Commit, info.OS, info.Arch)
		return
	}

	serviceConfig := svc.Config{
		Name:        serviceName,
		DisplayName: serviceDisplayName,
		Description: serviceDescription,
	}
	switch *serviceMode {
	case "install":
		// SCM and systemd start the bare binary; record the service entry point
		// and the absolute configuration path now, or the service would run in
		// foreground mode and ignore --config.
		// SCM 与 systemd 启动的是裸二进制；此处固定服务入口与绝对配置路径，
		// 否则服务会进入前台模式并忽略 --config。
		serviceConfig.Arguments = []string{"--service", "run"}
		if configPath != nil && *configPath != "" {
			absolute, err := filepath.Abs(*configPath)
			if err != nil {
				exitError("resolve config path", err)
			}
			serviceConfig.Arguments = append(serviceConfig.Arguments, "--config", absolute)
			serviceConfig.WorkingDirectory = filepath.Dir(absolute)
		} else if executable, err := os.Executable(); err == nil {
			serviceConfig.WorkingDirectory = filepath.Dir(executable)
		}
		if err := svc.Install(serviceConfig); err != nil {
			exitError("install service", err)
		}
		fmt.Println("service installed | 服务已安装")
		return
	case "uninstall":
		if err := svc.Uninstall(serviceConfig); err != nil {
			exitError("uninstall service", err)
		}
		fmt.Println("service uninstalled | 服务已卸载")
		return
	case "", "run":
	default:
		fmt.Fprintf(os.Stderr, "unknown service command %q | 未知服务命令 %q\n", *serviceMode, *serviceMode)
		os.Exit(2)
	}

	application := app.New(*configPath)
	lifecycle := &runner{application: application}

	if *serviceMode == "run" {
		if err := svc.Run(serviceConfig, lifecycle, nil); err != nil {
			exitError("run service", err)
		}
		return
	}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	if err := application.Start(ctx); err != nil {
		exitError("start", err)
	}
	<-ctx.Done()
	shutdownCtx, cancel := svc.ShutdownContext()
	defer cancel()
	if err := application.Stop(shutdownCtx); err != nil {
		exitError("stop", err)
	}
}

// exitError prints a bilingual error and exits with status 1.
// exitError 输出双语错误并以状态 1 退出。
func exitError(action string, err error) {
	fmt.Fprintf(os.Stderr, "error | 错误: %s: %v\n", action, err)
	os.Exit(1)
}
