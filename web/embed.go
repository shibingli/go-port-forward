// Package webui embeds the built Vue SPA assets served by the management server.
// It contains no application logic and performs no I/O.
// Package webui 嵌入管理服务提供的 Vue SPA 构建产物。
// 它不包含应用逻辑，也不执行 I/O。
package webui

import "embed"

// Dist is the Vite build output rooted at web/dist.
// Dist 是以 web/dist 为根的 Vite 构建产物。
//
// The all: prefix includes dotfiles such as the committed .gitkeep placeholder, so the
// package still compiles before the first frontend build.
// all: 前缀会包含 .gitkeep 等点文件，因此首次前端构建前该包仍可编译。
//
//go:embed all:dist
var Dist embed.FS
