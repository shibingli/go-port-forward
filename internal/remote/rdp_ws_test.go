package remote

import (
	"bytes"
	"net"
	"testing"
	"time"
)

// buildTestRDCleanPath builds a minimal RDCleanPath request for parser tests.
// buildTestRDCleanPath 构建用于解析测试的最小 RDCleanPath 请求。
func buildTestRDCleanPath(x224 []byte) []byte {
	body := append(derContext(0, derInteger(rdpCleanPathVersion)), derContext(2, derUTF8("127.0.0.1:3389"))...)
	body = append(body, derContext(3, derUTF8("gpf"))...)
	body = append(body, derContext(6, derOctet(x224))...)
	return derSequence(body)
}

// TestParseRDCleanPathRequest verifies the IronRDP request DER parser.
// TestParseRDCleanPathRequest 校验 IronRDP 请求 DER 解析器。
func TestParseRDCleanPathRequest(t *testing.T) {
	x224 := []byte{0x03, 0x00, 0x00, 0x13, 0x0e, 0xe0, 0x00, 0x00, 0x00, 0x00, 0x00, 0x01, 0x00, 0x08, 0x00, 0x03, 0x00, 0x00, 0x00}
	request, err := parseRDCleanPathRequest(buildTestRDCleanPath(x224))
	if err != nil {
		t.Fatalf("parseRDCleanPathRequest: %v", err)
	}
	if request.Destination != "127.0.0.1:3389" || request.ProxyAuth != "gpf" {
		t.Fatalf("request = %+v", request)
	}
	if !bytes.Equal(request.X224, x224) {
		t.Fatalf("X224 = %x, want %x", request.X224, x224)
	}
	if _, err := parseRDCleanPathRequest([]byte{0x30, 0x00}); err == nil {
		t.Fatal("empty request accepted")
	}
}

// TestRDPResponsePDUAndError verifies response encoding is a DER sequence.
// TestRDPResponsePDUAndError 校验响应编码为 DER 序列。
func TestRDPResponsePDUAndError(t *testing.T) {
	response := rdpResponsePDU([]byte{0x03, 0x00}, [][]byte{{0x01, 0x02}}, "127.0.0.1:3389")
	item, _, err := derRead(response, 0)
	if err != nil || item.tag != 0x30 || len(item.value) == 0 {
		t.Fatalf("response = %x, item=%+v err=%v", response, item, err)
	}
	failure := rdpErrorPDU(rdpTLSHandshakeError, 0)
	if item, _, err := derRead(failure, 0); err != nil || item.tag != 0x30 {
		t.Fatalf("error PDU = %x, item=%+v err=%v", failure, item, err)
	}
}

// TestReadTPKT verifies a TPKT frame is read and bounded.
// TestReadTPKT 校验 TPKT 帧读取与边界。
func TestReadTPKT(t *testing.T) {
	server, client := net.Pipe()
	defer server.Close()
	defer client.Close()
	go func() {
		_, _ = client.Write([]byte{0x03, 0x00, 0x00, 0x06, 0xaa, 0xbb})
	}()
	_ = server.SetReadDeadline(time.Now().Add(time.Second))
	frame, err := readTPKT(server)
	if err != nil {
		t.Fatalf("readTPKT: %v", err)
	}
	if !bytes.Equal(frame, []byte{0x03, 0x00, 0x00, 0x06, 0xaa, 0xbb}) {
		t.Fatalf("frame = %x", frame)
	}
}
