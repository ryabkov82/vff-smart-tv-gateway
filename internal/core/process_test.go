package core

import (
	"net"
	"os"
	"runtime"
	"testing"
)

func TestPortFreeDetectsBusyPort(t *testing.T) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	if err := PortFree(ln.Addr().String()); err == nil {
		t.Fatal("expected busy port")
	}
}

func TestStartFailureClosesDescriptors(t *testing.T) {
	if runtime.GOOS != "linux" {
		t.Skip("fd count is checked on linux")
	}
	before := fdCount(t)
	_, err := Start("/no/such/xray-binary", t.TempDir(), []byte(`{}`), "127.0.0.1:1")
	if err == nil {
		t.Fatal("expected start failure")
	}
	after := fdCount(t)
	if after > before {
		t.Fatalf("descriptor leak: before=%d after=%d", before, after)
	}
}

func fdCount(t *testing.T) int {
	t.Helper()
	ents, err := os.ReadDir("/proc/self/fd")
	if err != nil {
		t.Fatal(err)
	}
	return len(ents)
}
