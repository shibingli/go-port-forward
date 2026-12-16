package models

import (
	"errors"
	"strings"
	"testing"
)

// validAccessRule returns a valid access-rule fixture.
// validAccessRule 返回有效的访问规则夹具。
func validAccessRule() *AccessRule {
	return &AccessRule{
		Name:     "office",
		Action:   AccessAllow,
		Type:     AccessTypeIP,
		Value:    "203.0.113.10",
		Priority: DefaultAccessPriority,
		Enabled:  true,
	}
}

// TestNormalizeAndValidateAccessRuleNormalizes verifies matcher normalization.
// TestNormalizeAndValidateAccessRuleNormalizes 验证匹配器归一化。
func TestNormalizeAndValidateAccessRuleNormalizes(t *testing.T) {
	tests := []struct {
		name   string
		mutate func(*AccessRule)
		check  func(*testing.T, *AccessRule)
	}{
		{
			name: "ip canonicalized",
			mutate: func(r *AccessRule) {
				r.Name = " rule "
				r.Action = " ALLOW "
				r.Type = " IP "
				r.Value = " 2001:0DB8::1 "
			},
			check: func(t *testing.T, r *AccessRule) {
				t.Helper()
				if r.Name != "rule" || r.Action != AccessAllow || r.Type != AccessTypeIP {
					t.Fatalf("unexpected normalization: %+v", r)
				}
				if r.Value != "2001:db8::1" {
					t.Fatalf("Value = %q, want %q", r.Value, "2001:db8::1")
				}
			},
		},
		{
			name: "subnet masked",
			mutate: func(r *AccessRule) {
				r.Type = AccessTypeSubnet
				r.Value = " 192.168.1.9/24 "
			},
			check: func(t *testing.T, r *AccessRule) {
				t.Helper()
				if r.Value != "192.168.1.0/24" {
					t.Fatalf("Value = %q, want %q", r.Value, "192.168.1.0/24")
				}
			},
		},
		{
			name: "domain lowercased",
			mutate: func(r *AccessRule) {
				r.Type = AccessTypeDomain
				r.Value = " Example.COM "
			},
			check: func(t *testing.T, r *AccessRule) {
				t.Helper()
				if r.Value != "example.com" {
					t.Fatalf("Value = %q, want %q", r.Value, "example.com")
				}
			},
		},
		{
			name: "wildcard domain accepted",
			mutate: func(r *AccessRule) {
				r.Type = AccessTypeDomain
				r.Value = "*.example.com"
			},
			check: func(t *testing.T, r *AccessRule) {
				t.Helper()
				if r.Value == "" {
					t.Fatal("wildcard domain value was emptied")
				}
			},
		},
		{
			name: "geo uppercased",
			mutate: func(r *AccessRule) {
				r.Type = AccessTypeGeo
				r.Value = " cn "
			},
			check: func(t *testing.T, r *AccessRule) {
				t.Helper()
				if r.Value != "CN" {
					t.Fatalf("Value = %q, want CN", r.Value)
				}
			},
		},
		{
			name: "regex default field host",
			mutate: func(r *AccessRule) {
				r.Type = AccessTypeRegex
				r.Value = `^api\.`
			},
			check: func(t *testing.T, r *AccessRule) {
				t.Helper()
				if r.Field != FieldHost {
					t.Fatalf("Field = %q, want %q", r.Field, FieldHost)
				}
			},
		},
		{
			name: "regex explicit fields",
			mutate: func(r *AccessRule) {
				r.Type = AccessTypeRegex
				r.Field = FieldPath
				r.Value = `^/admin`
			},
			check: func(t *testing.T, r *AccessRule) {
				t.Helper()
				if r.Field != FieldPath || r.Value != `^/admin` {
					t.Fatalf("unexpected regex rule: %+v", r)
				}
			},
		},
		{
			name: "priority boundaries",
			mutate: func(r *AccessRule) {
				r.Priority = MaxAccessPriority
			},
			check: func(t *testing.T, r *AccessRule) {
				t.Helper()
				if r.Priority != MaxAccessPriority {
					t.Fatalf("Priority = %d, want %d", r.Priority, MaxAccessPriority)
				}
			},
		},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			rule := validAccessRule()
			tc.mutate(rule)
			if err := NormalizeAndValidateAccessRule(rule); err != nil {
				t.Fatalf("NormalizeAndValidateAccessRule() unexpected error: %v", err)
			}
			tc.check(t, rule)
		})
	}
}

// TestNormalizeAndValidateAccessRuleRejects verifies invalid access-rule input.
// TestNormalizeAndValidateAccessRuleRejects 验证无效访问规则输入。
func TestNormalizeAndValidateAccessRuleRejects(t *testing.T) {
	tests := []struct {
		name   string
		mutate func(*AccessRule)
	}{
		{name: "nil rule", mutate: nil},
		{name: "invalid action", mutate: func(r *AccessRule) { r.Action = "pass" }},
		{name: "empty name", mutate: func(r *AccessRule) { r.Name = "   " }},
		{name: "overlong name", mutate: func(r *AccessRule) { r.Name = strings.Repeat("x", MaxAccessRuleNameLen+1) }},
		{name: "negative priority", mutate: func(r *AccessRule) { r.Priority = -1 }},
		{name: "priority above maximum", mutate: func(r *AccessRule) { r.Priority = MaxAccessPriority + 1 }},
		{name: "empty type", mutate: func(r *AccessRule) { r.Type = "" }},
		{name: "unknown type", mutate: func(r *AccessRule) { r.Type = "cidr" }},
		{name: "invalid ip", mutate: func(r *AccessRule) { r.Value = "1.2.3.999" }},
		{name: "empty ip", mutate: func(r *AccessRule) { r.Value = "" }},
		{name: "invalid subnet", mutate: func(r *AccessRule) {
			r.Type = AccessTypeSubnet
			r.Value = "10.0.0.0/33"
		}},
		{name: "invalid domain", mutate: func(r *AccessRule) {
			r.Type = AccessTypeDomain
			r.Value = "bad_domain"
		}},
		{name: "empty wildcard domain", mutate: func(r *AccessRule) {
			r.Type = AccessTypeDomain
			r.Value = "*."
		}},
		{name: "geo not two letters", mutate: func(r *AccessRule) {
			r.Type = AccessTypeGeo
			r.Value = "CHN"
		}},
		{name: "geo not uppercase letters", mutate: func(r *AccessRule) {
			r.Type = AccessTypeGeo
			r.Value = "C1"
		}},
		{name: "empty regex", mutate: func(r *AccessRule) {
			r.Type = AccessTypeRegex
			r.Value = ""
		}},
		{name: "invalid regex", mutate: func(r *AccessRule) {
			r.Type = AccessTypeRegex
			r.Value = "("
		}},
		{name: "regex too long", mutate: func(r *AccessRule) {
			r.Type = AccessTypeRegex
			r.Value = strings.Repeat("a", 513)
		}},
		{name: "unsupported regex field", mutate: func(r *AccessRule) {
			r.Type = AccessTypeRegex
			r.Field = "body"
			r.Value = "secret"
		}},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			var rule *AccessRule
			if tc.mutate != nil {
				rule = validAccessRule()
				tc.mutate(rule)
			}
			err := NormalizeAndValidateAccessRule(rule)
			if !errors.Is(err, ErrInvalidAccessRule) {
				t.Fatalf("NormalizeAndValidateAccessRule() error = %v, want ErrInvalidAccessRule", err)
			}
		})
	}
}

// TestNormalizeAndValidateAccessRuleRegexFields verifies every supported regex field.
// TestNormalizeAndValidateAccessRuleRegexFields 验证所有支持的正则字段。
func TestNormalizeAndValidateAccessRuleRegexFields(t *testing.T) {
	fields := []AccessField{FieldIP, FieldHost, FieldPath, FieldUserAgent, FieldMethod}
	for _, field := range fields {
		t.Run(string(field), func(t *testing.T) {
			rule := validAccessRule()
			rule.Type = AccessTypeRegex
			rule.Field = field
			rule.Value = "."
			if err := NormalizeAndValidateAccessRule(rule); err != nil {
				t.Fatalf("NormalizeAndValidateAccessRule() field %q unexpected error: %v", field, err)
			}
		})
	}
}

// TestCreateAccessRuleRequestNormalize verifies request defaults and normalization.
// TestCreateAccessRuleRequestNormalize 验证请求默认值与归一化。
func TestCreateAccessRuleRequestNormalize(t *testing.T) {
	req := &CreateAccessRuleRequest{
		Name:   " office ",
		Action: " DENY ",
		Type:   " SUBNET ",
		Value:  " 192.168.1.9/24 ",
	}
	if err := req.NormalizeAndValidate(); err != nil {
		t.Fatalf("NormalizeAndValidate() unexpected error: %v", err)
	}
	if req.Name != "office" || req.Action != AccessDeny || req.Type != AccessTypeSubnet {
		t.Fatalf("unexpected request normalization: %+v", req)
	}
	if req.Value != "192.168.1.0/24" {
		t.Fatalf("Value = %q, want %q", req.Value, "192.168.1.0/24")
	}
	if req.Priority == nil || *req.Priority != DefaultAccessPriority {
		t.Fatalf("Priority = %v, want %d", req.Priority, DefaultAccessPriority)
	}
	if req.Enabled == nil || !*req.Enabled {
		t.Fatalf("Enabled = %v, want true", req.Enabled)
	}

	var nilReq *CreateAccessRuleRequest
	if err := nilReq.NormalizeAndValidate(); !errors.Is(err, ErrInvalidAccessRule) {
		t.Fatalf("nil request error = %v, want ErrInvalidAccessRule", err)
	}
	if got := nilReq.PriorityValue(); got != DefaultAccessPriority {
		t.Fatalf("nil PriorityValue() = %d, want %d", got, DefaultAccessPriority)
	}
	if got := nilReq.EnabledValue(); !got {
		t.Fatal("nil EnabledValue() = false, want true")
	}
}

// TestApplyAccessUpdate verifies partial update pointer handling.
// TestApplyAccessUpdate 验证局部更新指针处理。
func TestApplyAccessUpdate(t *testing.T) {
	rule := validAccessRule()
	newName := "updated"
	newAction := AccessDeny
	newType := AccessTypeDomain
	newField := FieldPath
	newValue := "example.com"
	newPriority := 7
	newEnabled := false

	ApplyAccessUpdate(rule, &UpdateAccessRuleRequest{
		Name:     &newName,
		Action:   &newAction,
		Type:     &newType,
		Field:    &newField,
		Value:    &newValue,
		Priority: &newPriority,
		Enabled:  &newEnabled,
	})
	if rule.Name != newName || rule.Action != newAction || rule.Type != newType || rule.Field != newField ||
		rule.Value != newValue || rule.Priority != newPriority || rule.Enabled != newEnabled {
		t.Fatalf("ApplyAccessUpdate did not apply all fields: %+v", rule)
	}

	rule = validAccessRule()
	ApplyAccessUpdate(rule, &UpdateAccessRuleRequest{Name: &newName})
	if rule.Name != newName || rule.Action != AccessAllow || rule.Value != "203.0.113.10" {
		t.Fatalf("partial update changed unrelated fields: %+v", rule)
	}

	var nilRule *AccessRule
	ApplyAccessUpdate(nilRule, nil)
	ApplyAccessUpdate(rule, nil)
	if rule.Name != newName {
		t.Fatalf("nil request changed rule: %+v", rule)
	}
}
