package web

import (
	"context"
	"errors"
	"io"
	"net/http"
	"strings"

	"github.com/shibingli/ydx/errs"
	"github.com/shibingli/ydx/json"
	"github.com/shibingli/ydx/log"
	"github.com/shibingli/ydx/router"

	"github.com/shibingli/go-port-forward/internal/models"
	"github.com/shibingli/go-port-forward/internal/version"
)

// decodeJSON reads a single JSON object and rejects unknown fields.
// decodeJSON 读取单个 JSON 对象并拒绝未知字段。
func (s *Server) decodeJSON(c *router.Ctx, destination any) error {
	contentType := strings.ToLower(strings.TrimSpace(c.Request.Header.Get("Content-Type")))
	// Requiring application/json also forces a CORS preflight for cross-origin
	// browser writes, which closes the no-CORS CSRF window.
	// 强制 application/json 也会让跨源浏览器写请求触发 CORS 预检，从而关闭 no-CORS CSRF 窗口。
	if !strings.HasPrefix(contentType, "application/json") {
		return errs.Detail(ErrDecodeBody, "Content-Type must be application/json | Content-Type 必须为 application/json")
	}
	c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, s.cfg.MaxBodyBytes)
	defer c.Request.Body.Close()
	decoder := json.NewDecoder(c.Request.Body)
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(destination); err != nil {
		if errors.Is(err, io.EOF) {
			return errs.Detail(ErrDecodeBody, "request body is required | 请求体不能为空")
		}
		return errs.WrapDetail(err, ErrDecodeBody, "decode request body | 解码请求体失败")
	}
	var extra any
	if err := decoder.Decode(&extra); !errors.Is(err, io.EOF) {
		return errs.Detail(ErrDecodeBody, "request body must contain a single JSON object | 请求体只能包含单个 JSON 对象")
	}
	return nil
}

// listRules handles GET /rules.
// listRules 处理 GET /rules。
func (s *Server) listRules(c *router.Ctx) {
	rules, err := s.rules.ListRules(c.Request.Context())
	if err != nil {
		s.writeAPIError(c, err)
		return
	}
	writeOK(c, http.StatusOK, rules, "")
}

// createRule handles POST /rules.
// createRule 处理 POST /rules。
func (s *Server) createRule(c *router.Ctx) {
	var request models.CreateRuleRequest
	if err := s.decodeJSON(c, &request); err != nil {
		s.writeAPIError(c, err)
		return
	}
	rule, err := s.rules.AddRule(c.Request.Context(), &request)
	if err != nil {
		s.writeAPIError(c, err)
		return
	}
	if message := s.syncFirewallOnCreate(c.Request.Context(), rule); message != "" {
		// Roll back a rule that would listen without its requested firewall opening.
		// 回滚无法按请求开放防火墙的规则，避免“已创建但策略未生效”。
		if deleteErr := s.rules.DeleteRule(c.Request.Context(), rule.ID); deleteErr != nil && s.logger != nil {
			s.logger.Error("rollback rule after firewall failure | 防火墙失败后回滚规则失败",
				log.Str("rule_id", rule.ID), log.Err(deleteErr))
		}
		s.writeAPIError(c, errs.Detail(ErrFirewallSync, "%s", message))
		return
	}
	message := ""
	if rule.Status == models.StatusError {
		message = "rule saved but failed to start | 规则已保存但启动失败: " + rule.ErrorMsg
	}
	writeOK(c, http.StatusCreated, rule, message)
}

// getRule handles GET /rules/:id.
// getRule 处理 GET /rules/:id。
func (s *Server) getRule(c *router.Ctx) {
	rule, err := s.rules.GetRule(c.Request.Context(), c.Param("id"))
	if err != nil {
		s.writeAPIError(c, err)
		return
	}
	writeOK(c, http.StatusOK, rule, "")
}

// updateRule handles PUT /rules/:id.
// updateRule 处理 PUT /rules/:id。
func (s *Server) updateRule(c *router.Ctx) {
	id := c.Param("id")
	var request models.UpdateRuleRequest
	if err := s.decodeJSON(c, &request); err != nil {
		s.writeAPIError(c, err)
		return
	}
	before, err := s.rules.GetRule(c.Request.Context(), id)
	if err != nil {
		s.writeAPIError(c, err)
		return
	}
	rule, err := s.rules.UpdateRule(c.Request.Context(), id, &request)
	if err != nil {
		s.writeAPIError(c, err)
		return
	}
	if message := s.syncFirewallOnUpdate(c.Request.Context(), before, rule); message != "" {
		s.writeAPIError(c, errs.Detail(ErrFirewallSync, "%s", message))
		return
	}
	message := ""
	if rule.Status == models.StatusError {
		message = "rule updated but failed to start | 规则已更新但启动失败: " + rule.ErrorMsg
	}
	writeOK(c, http.StatusOK, rule, message)
}

// deleteRule handles DELETE /rules/:id.
// deleteRule 处理 DELETE /rules/:id。
func (s *Server) deleteRule(c *router.Ctx) {
	id := c.Param("id")
	existing, err := s.rules.GetRule(c.Request.Context(), id)
	if err != nil {
		s.writeAPIError(c, err)
		return
	}
	if err := s.rules.DeleteRule(c.Request.Context(), id); err != nil {
		s.writeAPIError(c, err)
		return
	}
	if message := s.syncFirewallOnDelete(c.Request.Context(), existing); message != "" {
		s.writeAPIError(c, errs.Detail(ErrFirewallSync, "%s", message))
		return
	}
	writeOK(c, http.StatusOK, models.DeleteRuleResponse{ID: id, Deleted: true}, "")
}

// toggleRule handles PUT /rules/:id/toggle.
// toggleRule 处理 PUT /rules/:id/toggle。
func (s *Server) toggleRule(c *router.Ctx) {
	id := c.Param("id")
	var request models.ToggleRuleRequest
	if err := s.decodeJSON(c, &request); err != nil {
		s.writeAPIError(c, err)
		return
	}
	if request.Enabled == nil {
		s.writeAPIError(c, errs.Detail(models.ErrValidation, "enabled is required | enabled 字段不能为空"))
		return
	}
	before, err := s.rules.GetRule(c.Request.Context(), id)
	if err != nil {
		s.writeAPIError(c, err)
		return
	}
	rule, err := s.rules.ToggleRule(c.Request.Context(), id, *request.Enabled)
	if err != nil {
		s.writeAPIError(c, err)
		return
	}
	if message := s.syncFirewallOnUpdate(c.Request.Context(), before, rule); message != "" {
		s.writeAPIError(c, errs.Detail(ErrFirewallSync, "%s", message))
		return
	}
	writeOK(c, http.StatusOK, rule, "")
}

// replaceCertificate handles PUT /rules/:id/tls.
// replaceCertificate 处理 PUT /rules/:id/tls。
func (s *Server) replaceCertificate(c *router.Ctx) {
	if !s.requireSecureOrLoopback(c) {
		return
	}
	var request models.ReplaceCertificateRequest
	if err := s.decodeJSON(c, &request); err != nil {
		s.writeAPIError(c, err)
		return
	}
	request.CertPEM = strings.TrimSpace(request.CertPEM)
	request.KeyPEM = strings.TrimSpace(request.KeyPEM)
	if request.CertPEM == "" || request.KeyPEM == "" {
		s.writeAPIError(c, errs.Detail(models.ErrValidation, "cert_pem and key_pem are required | cert_pem 与 key_pem 不能为空"))
		return
	}
	if len(request.CertPEM) > 64<<10 || len(request.KeyPEM) > 64<<10 {
		s.writeAPIError(c, errs.Detail(models.ErrValidation, "certificate payload is too large | 证书载荷过大"))
		return
	}
	rule, err := s.rules.ReplaceCertificate(c.Request.Context(), c.Param("id"), request.CertPEM, request.KeyPEM)
	if err != nil {
		s.writeAPIError(c, err)
		return
	}
	writeOK(c, http.StatusOK, rule, "temporary certificate installed | 临时证书已安装")
}

// clearCertificate handles DELETE /rules/:id/tls.
// clearCertificate 处理 DELETE /rules/:id/tls。
func (s *Server) clearCertificate(c *router.Ctx) {
	rule, err := s.rules.ClearCertificate(c.Request.Context(), c.Param("id"))
	if err != nil {
		s.writeAPIError(c, err)
		return
	}
	writeOK(c, http.StatusOK, rule, "temporary certificate cleared | 临时证书已清除")
}

// globalStats handles GET /stats.
// globalStats 处理 GET /stats。
func (s *Server) globalStats(c *router.Ctx) {
	_, stats, err := s.rules.Snapshot(c.Request.Context())
	if err != nil {
		s.writeAPIError(c, err)
		return
	}
	writeOK(c, http.StatusOK, stats, "")
}

// dashboard handles GET /dashboard.
// dashboard 处理 GET /dashboard。
func (s *Server) dashboard(c *router.Ctx) {
	rules, stats, err := s.rules.Snapshot(c.Request.Context())
	if err != nil {
		s.writeAPIError(c, err)
		return
	}
	writeOK(c, http.StatusOK, models.DashboardResponse{Rules: rules, Stats: stats}, "")
}

// meta handles GET /meta.
// meta 处理 GET /meta。
func (s *Server) meta(c *router.Ctx) {
	writeOK(c, http.StatusOK, metaResponse{
		Info:            version.Current(),
		RemoteAvailable: s.remote != nil,
	}, "")
}

// metaResponse augments build information with runtime capabilities.
// metaResponse 在构建信息上附加运行期能力。
type metaResponse struct {
	version.Info
	// RemoteAvailable reports whether remote host control is registered. | RemoteAvailable 报告远程主机控制是否已注册。
	RemoteAvailable bool `json:"remote_available"`
}

// syncFirewallOnCreate adds a firewall rule when requested.
// syncFirewallOnCreate 在需要时添加防火墙规则。
func (s *Server) syncFirewallOnCreate(ctx context.Context, rule *models.ForwardRule) string {
	if s.firewall == nil || rule == nil || !rule.AddFirewall || !rule.Enabled {
		return ""
	}
	if err := s.firewall.AddRule(ctx, firewallRule(rule)); err != nil {
		s.logFirewallError("add", rule, err)
		return "rule saved, but firewall sync failed | 规则已保存，但防火墙同步失败: " + err.Error()
	}
	return ""
}

// syncFirewallOnDelete removes a firewall rule when requested.
// syncFirewallOnDelete 在需要时删除防火墙规则。
func (s *Server) syncFirewallOnDelete(ctx context.Context, rule *models.ForwardRule) string {
	if s.firewall == nil || rule == nil || !rule.AddFirewall {
		return ""
	}
	if err := s.firewall.DeleteRule(ctx, firewallRule(rule)); err != nil {
		s.logFirewallError("delete", rule, err)
		return "rule deleted, but firewall cleanup failed | 规则已删除，但防火墙清理失败: " + err.Error()
	}
	return ""
}

// syncFirewallOnUpdate reconciles firewall state after an update.
// syncFirewallOnUpdate 在更新后协调防火墙状态。
func (s *Server) syncFirewallOnUpdate(ctx context.Context, before, after *models.ForwardRule) string {
	if s.firewall == nil || before == nil || after == nil {
		return ""
	}
	oldManaged := before.AddFirewall && before.Enabled
	newManaged := after.AddFirewall && after.Enabled
	switch {
	case !newManaged && oldManaged:
		if err := s.firewall.DeleteRule(ctx, firewallRule(before)); err != nil {
			s.logFirewallError("delete", before, err)
			return "rule updated, but firewall cleanup failed | 规则已更新，但防火墙清理失败: " + err.Error()
		}
		return ""
	case newManaged && !oldManaged:
		if err := s.firewall.AddRule(ctx, firewallRule(after)); err != nil {
			s.logFirewallError("add", after, err)
			return "rule updated, but firewall sync failed | 规则已更新，但防火墙同步失败: " + err.Error()
		}
		return ""
	case newManaged && oldManaged:
		if before.ListenPort == after.ListenPort && models.NormalizeProtocol(before.Protocol) == models.NormalizeProtocol(after.Protocol) {
			return ""
		}
		if err := s.firewall.DeleteRule(ctx, firewallRule(before)); err != nil {
			s.logFirewallError("delete", before, err)
			return "rule updated, but old firewall cleanup failed | 规则已更新，但旧防火墙规则清理失败: " + err.Error()
		}
		if err := s.firewall.AddRule(ctx, firewallRule(after)); err != nil {
			s.logFirewallError("add", after, err)
			return "rule updated, but new firewall sync failed | 规则已更新，但新防火墙规则同步失败: " + err.Error()
		}
	}
	return ""
}

// logFirewallError logs a firewall synchronization failure.
// logFirewallError 记录防火墙同步失败。
func (s *Server) logFirewallError(action string, rule *models.ForwardRule, err error) {
	if s.logger == nil {
		return
	}
	s.logger.Warn("firewall synchronization failed | 防火墙同步失败",
		log.Str("action", action),
		log.Str("rule_id", rule.ID),
		log.Str("rule_name", rule.Name),
		log.Err(err),
	)
}
