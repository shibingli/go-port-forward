package firewall

import (
	"slices"
	"testing"

	"github.com/shibingli/go-port-forward/internal/models"
)

// TestProtocols verifies protocol expansion, including both and L7 rules.
// TestProtocols 校验协议展开，包括 both 与七层规则。
func TestProtocols(t *testing.T) {
	cases := []struct {
		name     string
		protocol models.Protocol
		want     []string
	}{
		{name: "tcp", protocol: models.ProtocolTCP, want: []string{"tcp"}},
		{name: "udp", protocol: models.ProtocolUDP, want: []string{"udp"}},
		{name: "both", protocol: models.ProtocolBoth, want: []string{"tcp", "udp"}},
		{name: "http", protocol: models.ProtocolHTTP, want: []string{"tcp"}},
		{name: "https", protocol: models.ProtocolHTTPS, want: []string{"tcp"}},
		{name: "unknown", protocol: models.Protocol("sctp"), want: nil},
	}
	for _, testCase := range cases {
		t.Run(testCase.name, func(t *testing.T) {
			got := protocols(Rule{Protocol: testCase.protocol})
			if !slices.Equal(got, testCase.want) {
				t.Fatalf("protocols(%q) = %v, want %v", testCase.protocol, got, testCase.want)
			}
		})
	}
}
