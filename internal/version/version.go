// Package version exposes build-time version information.
// It reads values injected through -ldflags and never performs network or file I/O.
// Package version 暴露构建期版本信息。
// 它读取通过 -ldflags 注入的值，不执行任何网络或文件 I/O。
package version

import "runtime"

var (
	// Version is the release version injected at build time. | Version 是构建期注入的发布版本。
	Version = "dev"
	// BuildTime is the UTC build timestamp injected at build time. | BuildTime 是构建期注入的 UTC 时间戳。
	BuildTime = "unknown"
	// Commit is the source commit injected at build time. | Commit 是构建期注入的源码提交号。
	Commit = "unknown"
)

// Info is the immutable build information returned by the meta API.
// Info 是 meta API 返回的不可变构建信息。
type Info struct {
	// Version is the release version. | Version 是发布版本。
	Version string `json:"version"`
	// BuildTime is the UTC build timestamp. | BuildTime 是 UTC 构建时间。
	BuildTime string `json:"build_time"`
	// Commit is the source commit. | Commit 是源码提交号。
	Commit string `json:"commit"`
	// GoVersion is the Go runtime version used to build the binary. | GoVersion 是构建二进制使用的 Go 运行时版本。
	GoVersion string `json:"go_version"`
	// OS is the target operating system. | OS 是目标操作系统。
	OS string `json:"os"`
	// Arch is the target architecture. | Arch 是目标架构。
	Arch string `json:"arch"`
}

// Current returns the build information of the running binary.
// Current 返回当前运行二进制的构建信息。
func Current() Info {
	return Info{
		Version:   Version,
		BuildTime: BuildTime,
		Commit:    Commit,
		GoVersion: runtime.Version(),
		OS:        runtime.GOOS,
		Arch:      runtime.GOARCH,
	}
}
