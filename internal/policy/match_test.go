package policy

import (
	"net"
	"testing"
)

func TestMatcherLabelBoundary(t *testing.T) {
	m := New([]string{"YouTube.com.", "googlevideo.com"})
	cases := map[string]bool{
		"youtube.com":           true,
		"www.youtube.com":       true,
		"WWW.YOUTUBE.COM.":      true,
		"notyoutube.com":        false,
		"youtube.com.evil.test": false,
		"r1.googlevideo.com":    true,
		"example.com":           false,
		"1.2.3.4":               false,
		"":                      false,
	}
	for name, want := range cases {
		if got := m.Allowed(name); got != want {
			t.Fatalf("%q: got %v want %v", name, got, want)
		}
	}
}

func TestAllowIP(t *testing.T) {
	allow := []net.IP{net.ParseIP("192.168.0.20")}
	if !AllowIP(allow, net.ParseIP("192.168.0.20")) {
		t.Fatal("expected allow")
	}
	if AllowIP(allow, net.ParseIP("192.168.0.21")) {
		t.Fatal("foreign IP must be denied")
	}
}
