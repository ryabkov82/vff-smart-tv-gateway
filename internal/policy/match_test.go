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

func TestAllowSourcePrefix(t *testing.T) {
	_, lan, err := net.ParseCIDR("192.168.0.0/24")
	if err != nil {
		t.Fatal(err)
	}
	if !AllowSource(nil, []*net.IPNet{lan}, net.ParseIP("192.168.0.88")) {
		t.Fatal("LAN source must be allowed")
	}
	if AllowSource(nil, []*net.IPNet{lan}, net.ParseIP("192.168.1.88")) {
		t.Fatal("source outside the Wi-Fi prefix must be denied")
	}
	if AllowSource(nil, nil, net.ParseIP("192.168.0.88")) {
		t.Fatal("empty allow lists must deny")
	}
}
