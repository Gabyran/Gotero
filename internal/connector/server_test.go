package connector

import (
	"io"
	"net"
	"strings"
	"testing"
	"time"
)

func rawExchange(t *testing.T, addr, request string) (string, error) {
	t.Helper()
	conn, err := net.DialTimeout("tcp", addr, 2*time.Second)
	if err != nil {
		t.Fatalf("dial: %v", err)
	}
	defer conn.Close()
	_ = conn.SetDeadline(time.Now().Add(3 * time.Second))
	if _, err := conn.Write([]byte(request)); err != nil {
		t.Fatalf("write: %v", err)
	}
	data, err := io.ReadAll(conn)
	return string(data), err
}

func hostOf(t *testing.T, e *testEnv) string {
	t.Helper()
	return strings.TrimPrefix(e.ts.URL, "http://")
}

func expectRawContains(t *testing.T, raw, want string) {
	t.Helper()
	if !strings.Contains(raw, want) {
		t.Fatalf("raw response %q does not contain %q", raw, want)
	}
}
