// Package remote implements remote host control for SSH terminals, VNC bridges,
// RDP launch files, and encrypted host credential storage.
// It does not own HTTP routing, front-end assets, or credential approval flows.
// Package remote 实现 SSH 终端、VNC 桥接、RDP 启动文件与加密主机凭证存储的远程主机控制。
// 它不拥有 HTTP 路由、前端资产或凭证审批流程。
package remote

import "github.com/shibingli/ydx/errs"

// Service level sentinel errors. Every message is bilingual so callers can
// surface it directly without translating.
// 服务级哨兵错误。每条消息均为双语，调用方可直接展示而无需翻译。
var (
	// ErrClosed indicates that the service rejected work after shutdown. | ErrClosed 表示服务在关闭后拒绝工作。
	ErrClosed = errs.New("remote control service is closed | 远程控制服务已关闭")
	// ErrSessionLimit indicates that remote.max_sessions is exhausted. | ErrSessionLimit 表示 remote.max_sessions 已耗尽。
	ErrSessionLimit = errs.New("remote session limit reached | 远程会话数已达上限")
	// ErrShutdownTimeout indicates that active sessions did not stop in time. | ErrShutdownTimeout 表示活动会话未及时停止。
	ErrShutdownTimeout = errs.New("remote shutdown timed out | 远程服务关闭超时")
	// ErrHostKeyMismatch indicates a TOFU fingerprint mismatch. | ErrHostKeyMismatch 表示 TOFU 指纹不匹配。
	ErrHostKeyMismatch = errs.New("SSH host key fingerprint mismatch | SSH 主机密钥指纹不匹配")
	// ErrHostKeyMissing indicates that the server returned no host key. | ErrHostKeyMissing 表示服务端未返回主机密钥。
	ErrHostKeyMissing = errs.New("SSH host key is missing | SSH 主机密钥缺失")
	// ErrCredentials indicates missing or undecryptable credentials. | ErrCredentials 表示凭证缺失或无法解密。
	ErrCredentials = errs.New("host credentials are invalid | 主机凭证无效")
	// ErrDial indicates that the remote TCP dial failed. | ErrDial 表示远程 TCP 拨号失败。
	ErrDial = errs.New("dial remote host failed | 连接远程主机失败")
	// ErrSSH indicates an SSH handshake, authentication, or shell failure. | ErrSSH 表示 SSH 握手、认证或 Shell 失败。
	ErrSSH = errs.New("SSH session failed | SSH 会话失败")
	// ErrVNC indicates a VNC bridge failure. | ErrVNC 表示 VNC 桥接失败。
	ErrVNC = errs.New("VNC session failed | VNC 会话失败")
	// ErrRDP indicates that an RDP launch file cannot be rendered. | ErrRDP 表示无法生成 RDP 启动文件。
	ErrRDP = errs.New("RDP file generation failed | RDP 文件生成失败")
	// ErrInvalidMessage indicates a malformed WebSocket control message. | ErrInvalidMessage 表示 WebSocket 控制消息格式非法。
	ErrInvalidMessage = errs.New("invalid WebSocket message | WebSocket 消息非法")
	// ErrSecret indicates an encryption, decryption, or key handling failure. | ErrSecret 表示加密、解密或密钥处理失败。
	ErrSecret = errs.New("credential encryption failed | 凭证加密失败")
	// ErrKeyFile indicates an invalid or unreadable master key file. | ErrKeyFile 表示主密钥文件非法或不可读。
	ErrKeyFile = errs.New("credential key file is invalid | 凭证密钥文件非法")
	// ErrKeyMismatch indicates the master key no longer matches stored credentials.
	// ErrKeyMismatch 表示主密钥与已存凭证不再匹配。
	ErrKeyMismatch = errs.New("credential key does not match stored hosts | 凭证主密钥与已存主机不匹配")
	// ErrHostConflict indicates a concurrent host change won the race.
	// ErrHostConflict 表示并发主机变更赢得竞争。
	ErrHostConflict = errs.New("host changed concurrently | 主机已被并发修改")
	// ErrIdleTimeout indicates that a session was closed for inactivity. | ErrIdleTimeout 表示会话因空闲而关闭。
	ErrIdleTimeout = errs.New("remote session timed out | 远程会话空闲超时")
	// ErrTargetClosed indicates that the target closed the connection. | ErrTargetClosed 表示目标关闭了连接。
	ErrTargetClosed = errs.New("remote target closed the connection | 远程目标关闭了连接")
)
