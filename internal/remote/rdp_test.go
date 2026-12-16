package remote

import (
	"bytes"
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/shibingli/go-port-forward/internal/models"
)

// TestRDPFile verifies content, protocol guard, and password absence.
// TestRDPFile 验证内容、协议守卫与密码缺失。
func TestRDPFile(t *testing.T) {
	service, _ := newTestService(t)
	ctx := context.Background()
	password := "rdp-secret-password"
	host := mustCreateHost(t, service, &models.CreateHostRequest{
		Name:     "Office PC",
		Address:  "10.4.4.4",
		Protocol: models.HostProtocolRDP,
		Username: "Administrator",
		Password: password,
		Port:     3390,
	})
	if host.AuthType != models.HostAuthNone || host.HasPassword || host.PasswordEnc != "" {
		// RDP files never embed passwords, so secrets must not be persisted for RDP.
		// RDP 文件不内嵌密码，因此 RDP 主机不得持久化机密。
		t.Fatalf("RDP host credentials = auth %q has_password=%v enc=%q, want none", host.AuthType, host.HasPassword, host.PasswordEnc)
	}

	filename, content, err := service.RDPFile(ctx, host.ID)
	if err != nil {
		t.Fatalf("RDPFile: %v", err)
	}
	if filename != "Office PC.rdp" {
		t.Fatalf("filename = %q, want %q", filename, "Office PC.rdp")
	}
	text := string(content)
	for _, required := range []string{
		"full address:s:10.4.4.4:3390\r\n",
		"username:s:Administrator\r\n",
		"prompt for credentials:i:1\r\n",
		"authentication level:i:2\r\n",
	} {
		if !strings.Contains(text, required) {
			t.Fatalf("RDP file missing %q:\n%s", required, text)
		}
	}
	if strings.Contains(text, password) {
		t.Fatal("RDP file contains credential material | RDP 文件包含凭证材料")
	}
	if strings.Contains(text, "\n\n") {
		t.Fatal("RDP file contains blank lines | RDP 文件包含空行")
	}

	sshHost := mustCreateHost(t, service, &models.CreateHostRequest{
		Name:     "ssh-host",
		Address:  "10.4.4.5",
		Protocol: models.HostProtocolSSH,
		Username: "root",
		Password: "x",
	})
	if _, _, err := service.RDPFile(ctx, sshHost.ID); !errors.Is(err, models.ErrHostProtocol) {
		t.Fatalf("RDPFile(ssh) error = %v, want ErrHostProtocol", err)
	}
	if _, _, err := service.RDPFile(ctx, models.NewID()); !errors.Is(err, models.ErrHostNotFound) {
		t.Fatalf("RDPFile(missing) error = %v, want ErrHostNotFound", err)
	}
}

// TestRDPFileSanitizesValues verifies newline injection and filename cleanup.
// TestRDPFileSanitizesValues 验证换行注入与文件名清理。
func TestRDPFileSanitizesValues(t *testing.T) {
	if got := sanitizeRDPValue("user\r\nfull address:s:evil\x00"); got != "userfull address:s:evil" {
		t.Fatalf("sanitizeRDPValue = %q", got)
	}
	if got := sanitizeRDPValue("  spaced  "); got != "spaced" {
		t.Fatalf("sanitizeRDPValue(trim) = %q", got)
	}

	service, _ := newTestService(t)
	host := mustCreateHost(t, service, &models.CreateHostRequest{
		Name:     `bad<>:"/\|?* name`,
		Address:  "10.5.5.5",
		Protocol: models.HostProtocolRDP,
		Username: "user",
	})
	filename, content, err := service.RDPFile(context.Background(), host.ID)
	if err != nil {
		t.Fatalf("RDPFile: %v", err)
	}
	if !strings.HasSuffix(filename, ".rdp") {
		t.Fatalf("filename %q lacks .rdp suffix", filename)
	}
	for _, invalid := range []string{"<", ">", ":", `"`, "/", "\\", "|", "?", "*"} {
		if strings.Contains(filename, invalid) {
			t.Fatalf("filename %q contains invalid character %q", filename, invalid)
		}
	}
	if strings.Contains(filename, "..") {
		t.Fatalf("filename %q contains path traversal", filename)
	}
	if bytes.Contains(content, []byte("\x00")) {
		t.Fatal("RDP file contains NUL | RDP 文件包含 NUL")
	}
	if !strings.Contains(string(content), "username:s:user\r\n") {
		t.Fatalf("RDP file missing username line:\n%s", content)
	}
}
