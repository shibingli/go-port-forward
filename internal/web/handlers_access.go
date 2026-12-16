package web

import (
	"net/http"

	"github.com/shibingli/ydx/router"

	"github.com/shibingli/go-port-forward/internal/models"
)

// listAccessRules handles GET /access/rules.
// listAccessRules 处理 GET /access/rules。
func (s *Server) listAccessRules(c *router.Ctx) {
	if s.accessRules == nil {
		writeError(c, http.StatusNotImplemented, CodeNotSupported, "access control is unavailable | 访问控制不可用", false)
		return
	}
	rules, err := s.accessRules.List(c.Request.Context())
	if err != nil {
		s.writeAPIError(c, err)
		return
	}
	writeOK(c, http.StatusOK, rules, "")
}

// createAccessRule handles POST /access/rules.
// createAccessRule 处理 POST /access/rules。
func (s *Server) createAccessRule(c *router.Ctx) {
	if s.accessRules == nil {
		writeError(c, http.StatusNotImplemented, CodeNotSupported, "access control is unavailable | 访问控制不可用", false)
		return
	}
	var request models.CreateAccessRuleRequest
	if err := s.decodeJSON(c, &request); err != nil {
		s.writeAPIError(c, err)
		return
	}
	rule, err := s.accessRules.Create(c.Request.Context(), &request)
	if err != nil {
		s.writeAPIError(c, err)
		return
	}
	writeOK(c, http.StatusCreated, rule, "")
}

// getAccessRule handles GET /access/rules/:id.
// getAccessRule 处理 GET /access/rules/:id。
func (s *Server) getAccessRule(c *router.Ctx) {
	if s.accessRules == nil {
		writeError(c, http.StatusNotImplemented, CodeNotSupported, "access control is unavailable | 访问控制不可用", false)
		return
	}
	rule, err := s.accessRules.Get(c.Request.Context(), c.Param("id"))
	if err != nil {
		s.writeAPIError(c, err)
		return
	}
	writeOK(c, http.StatusOK, rule, "")
}

// updateAccessRule handles PUT /access/rules/:id.
// updateAccessRule 处理 PUT /access/rules/:id。
func (s *Server) updateAccessRule(c *router.Ctx) {
	if s.accessRules == nil {
		writeError(c, http.StatusNotImplemented, CodeNotSupported, "access control is unavailable | 访问控制不可用", false)
		return
	}
	var request models.UpdateAccessRuleRequest
	if err := s.decodeJSON(c, &request); err != nil {
		s.writeAPIError(c, err)
		return
	}
	rule, err := s.accessRules.Update(c.Request.Context(), c.Param("id"), &request)
	if err != nil {
		s.writeAPIError(c, err)
		return
	}
	writeOK(c, http.StatusOK, rule, "")
}

// deleteAccessRule handles DELETE /access/rules/:id.
// deleteAccessRule 处理 DELETE /access/rules/:id。
func (s *Server) deleteAccessRule(c *router.Ctx) {
	if s.accessRules == nil {
		writeError(c, http.StatusNotImplemented, CodeNotSupported, "access control is unavailable | 访问控制不可用", false)
		return
	}
	id := c.Param("id")
	if err := s.accessRules.Delete(c.Request.Context(), id); err != nil {
		s.writeAPIError(c, err)
		return
	}
	writeOK(c, http.StatusOK, models.DeleteRuleResponse{ID: id, Deleted: true}, "")
}

// accessStatus handles GET /access/status.
// accessStatus 处理 GET /access/status。
func (s *Server) accessStatus(c *router.Ctx) {
	if s.accessRules == nil {
		writeError(c, http.StatusNotImplemented, CodeNotSupported, "access control is unavailable | 访问控制不可用", false)
		return
	}
	writeOK(c, http.StatusOK, s.accessRules.Status(), "")
}
