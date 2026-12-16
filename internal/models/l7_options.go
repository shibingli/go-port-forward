package models

// boolDefaultTrue reports a tri-state flag where nil means enabled.
// boolDefaultTrue 报告三态开关；nil 表示启用。
func boolDefaultTrue(value *bool) bool {
	return value == nil || *value
}

// WebSocketsAllowed reports whether HTTP/HTTPS WebSocket upgrades are enabled.
// WebSocketsAllowed 报告 HTTP/HTTPS WebSocket 升级是否启用。
func (r *ForwardRule) WebSocketsAllowed() bool {
	if r == nil {
		return false
	}
	return boolDefaultTrue(r.WebSocketEnabled)
}

// SSEAllowed reports whether HTTP/HTTPS SSE streaming is enabled.
// SSEAllowed 报告 HTTP/HTTPS SSE 流式响应是否启用。
func (r *ForwardRule) SSEAllowed() bool {
	if r == nil {
		return false
	}
	return boolDefaultTrue(r.SSEEnabled)
}

// HeaderForwardingEnabled reports whether X-Forwarded-* metadata is added.
// HeaderForwardingEnabled 报告是否添加 X-Forwarded-* 元数据。
func (r *ForwardRule) HeaderForwardingEnabled() bool {
	if r == nil {
		return false
	}
	return boolDefaultTrue(r.HeaderForwarding)
}
