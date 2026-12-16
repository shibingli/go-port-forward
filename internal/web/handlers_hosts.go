package web

import (
	"net/http"
	"strings"

	"github.com/shibingli/ydx/errs"
	"github.com/shibingli/ydx/router"

	"github.com/shibingli/go-port-forward/internal/models"
)

// listHostGroups handles GET /host-groups.
// listHostGroups 处理 GET /host-groups。
func (s *Server) listHostGroups(c *router.Ctx) {
	groups, err := s.remote.ListGroups(c.Request.Context())
	if err != nil {
		s.writeAPIError(c, err)
		return
	}
	writeOK(c, http.StatusOK, groups, "")
}

// getHostGroup handles GET /host-groups/:id.
// getHostGroup 处理 GET /host-groups/:id。
func (s *Server) getHostGroup(c *router.Ctx) {
	id := c.Param("id")
	groups, err := s.remote.ListGroups(c.Request.Context())
	if err != nil {
		s.writeAPIError(c, err)
		return
	}
	for _, group := range groups {
		if group.ID == id {
			writeOK(c, http.StatusOK, group, "")
			return
		}
	}
	s.writeAPIError(c, models.ErrHostGroupNotFound)
}

// createHostGroup handles POST /host-groups.
// createHostGroup 处理 POST /host-groups。
func (s *Server) createHostGroup(c *router.Ctx) {
	var request models.CreateHostGroupRequest
	if err := s.decodeJSON(c, &request); err != nil {
		s.writeAPIError(c, err)
		return
	}
	group, err := s.remote.CreateGroup(c.Request.Context(), &request)
	if err != nil {
		s.writeAPIError(c, err)
		return
	}
	writeOK(c, http.StatusCreated, group, "")
}

// updateHostGroup handles PUT /host-groups/:id.
// updateHostGroup 处理 PUT /host-groups/:id。
func (s *Server) updateHostGroup(c *router.Ctx) {
	var request models.UpdateHostGroupRequest
	if err := s.decodeJSON(c, &request); err != nil {
		s.writeAPIError(c, err)
		return
	}
	group, err := s.remote.UpdateGroup(c.Request.Context(), c.Param("id"), &request)
	if err != nil {
		s.writeAPIError(c, err)
		return
	}
	writeOK(c, http.StatusOK, group, "")
}

// deleteHostGroup handles DELETE /host-groups/:id.
// deleteHostGroup 处理 DELETE /host-groups/:id。
func (s *Server) deleteHostGroup(c *router.Ctx) {
	id := c.Param("id")
	if err := s.remote.DeleteGroup(c.Request.Context(), id); err != nil {
		s.writeAPIError(c, err)
		return
	}
	writeOK(c, http.StatusOK, models.DeleteRuleResponse{ID: id, Deleted: true}, "")
}

// listHosts handles GET /hosts.
// listHosts 处理 GET /hosts。
func (s *Server) listHosts(c *router.Ctx) {
	query := strings.TrimSpace(c.Query("q"))
	groupID := strings.TrimSpace(c.Query("group_id"))
	hosts, err := s.remote.ListHosts(c.Request.Context(), query, groupID)
	if err != nil {
		s.writeAPIError(c, err)
		return
	}
	writeOK(c, http.StatusOK, models.HostViews(hosts), "")
}

// createHost handles POST /hosts.
// createHost 处理 POST /hosts。
func (s *Server) createHost(c *router.Ctx) {
	var request models.CreateHostRequest
	if err := s.decodeJSON(c, &request); err != nil {
		s.writeAPIError(c, err)
		return
	}
	if (request.PrivateKey != "" || request.Passphrase != "") && !s.requireSecureOrLoopback(c) {
		return
	}
	host, err := s.remote.CreateHost(c.Request.Context(), &request)
	if err != nil {
		s.writeAPIError(c, err)
		return
	}
	view := host.View()
	writeOK(c, http.StatusCreated, view, "")
}

// getHost handles GET /hosts/:id.
// getHost 处理 GET /hosts/:id。
func (s *Server) getHost(c *router.Ctx) {
	host, err := s.remote.GetHost(c.Request.Context(), c.Param("id"))
	if err != nil {
		s.writeAPIError(c, err)
		return
	}
	writeOK(c, http.StatusOK, host.View(), "")
}

// updateHost handles PUT /hosts/:id.
// updateHost 处理 PUT /hosts/:id。
func (s *Server) updateHost(c *router.Ctx) {
	var request models.UpdateHostRequest
	if err := s.decodeJSON(c, &request); err != nil {
		s.writeAPIError(c, err)
		return
	}
	if privateKeyPresent(request.PrivateKey) || privateKeyPresent(request.Passphrase) {
		if !s.requireSecureOrLoopback(c) {
			return
		}
	}
	host, err := s.remote.UpdateHost(c.Request.Context(), c.Param("id"), &request)
	if err != nil {
		s.writeAPIError(c, err)
		return
	}
	writeOK(c, http.StatusOK, host.View(), "")
}

// privateKeyPresent reports whether a secret pointer carries a non-empty value.
// privateKeyPresent 报告机密指针是否携带非空值。
func privateKeyPresent(value *string) bool {
	return value != nil && strings.TrimSpace(*value) != ""
}

// deleteHost handles DELETE /hosts/:id.
// deleteHost 处理 DELETE /hosts/:id。
func (s *Server) deleteHost(c *router.Ctx) {
	id := c.Param("id")
	if err := s.remote.DeleteHost(c.Request.Context(), id); err != nil {
		s.writeAPIError(c, err)
		return
	}
	writeOK(c, http.StatusOK, models.DeleteRuleResponse{ID: id, Deleted: true}, "")
}

// resetHostFingerprint handles DELETE /hosts/:id/fingerprint.
// resetHostFingerprint 处理 DELETE /hosts/:id/fingerprint。
func (s *Server) resetHostFingerprint(c *router.Ctx) {
	host, err := s.remote.ResetFingerprint(c.Request.Context(), c.Param("id"))
	if err != nil {
		s.writeAPIError(c, err)
		return
	}
	writeOK(c, http.StatusOK, host.View(), "host key fingerprint reset | 主机密钥指纹已重置")
}

// hostRDPFile handles GET /hosts/:id/rdp.
// hostRDPFile 处理 GET /hosts/:id/rdp。
func (s *Server) hostRDPFile(c *router.Ctx) {
	filename, content, err := s.remote.RDPFile(c.Request.Context(), c.Param("id"))
	if err != nil {
		s.writeAPIError(c, err)
		return
	}
	if len(content) == 0 {
		s.writeAPIError(c, errs.Detail(models.ErrInvalidHost, "RDP file is empty | RDP 文件为空"))
		return
	}
	filename = strings.ReplaceAll(filename, "\"", "")
	if filename == "" {
		filename = "remote.rdp"
	}
	c.SetHeader("Content-Disposition", "attachment; filename=\""+filename+"\"")
	c.SetHeader("Cache-Control", "no-store")
	_ = c.Blob(http.StatusOK, "application/x-rdp; charset=utf-8", content)
}
