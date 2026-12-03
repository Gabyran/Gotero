package connector

import (
	"errors"
	"net"
	"strings"
	"testing"
)

func TestStartDetectsPortInUseByAnotherProcess(t *testing.T) {
	blocker, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer blocker.Close()
	port := blocker.Addr().(*net.TCPAddr).Port

	store := NewMemoryStore()
	srv, err := New(Config{Host: "127.0.0.1", Port: port, Store: store})
	if err != nil {
		t.Fatal(err)
	}
	err = srv.Start()
	if err == nil {
		srv.Close()
		t.Fatalf("expected bind to fail")
	}
	if !IsPortInUse(err) {
		t.Fatalf("expected PortInUseError, got %v", err)
	}
	var portErr *PortInUseError
	if !errors.As(err, &portErr) {
		t.Fatalf("expected PortInUseError type")
	}
	if portErr.Port != port || portErr.Zotero {
		t.Fatalf("unexpected error fields: %+v", portErr)
	}
	if !strings.Contains(err.Error(), "already in use") {
		t.Fatalf("error message = %q", err.Error())
	}
}
