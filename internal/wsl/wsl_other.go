//go:build !windows

package wsl

import "github.com/shibingli/go-port-forward/internal/models"

// wslInstalled always reports false off Windows.
// wslInstalled 在非 Windows 平台上恒为 false。
func wslInstalled() bool { return false }

// wsl2Enabled always reports false off Windows.
// wsl2Enabled 在非 Windows 平台上恒为 false。
func wsl2Enabled() bool { return false }

// ListDistros returns ErrNotSupported off Windows.
// ListDistros 在非 Windows 平台上返回 ErrNotSupported。
func ListDistros() ([]models.WSLDistro, error) { return nil, ErrNotSupported }

// GetIP returns ErrNotSupported off Windows.
// GetIP 在非 Windows 平台上返回 ErrNotSupported。
func GetIP(string) (string, error) { return "", ErrNotSupported }

// ListPorts returns ErrNotSupported off Windows.
// ListPorts 在非 Windows 平台上返回 ErrNotSupported。
func ListPorts(string) ([]models.WSLPort, error) { return nil, ErrNotSupported }
