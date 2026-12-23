package lifecycle

import "testing"

func TestLocalIPv4PresentLoopback(t *testing.T) {
	if !LocalIPv4Present("127.0.0.1") {
		t.Fatal("loopback must be treated as present")
	}
	if LocalIPv4Present("203.0.113.10") {
		t.Fatal("documentation address must not be treated as a local interface")
	}
}
