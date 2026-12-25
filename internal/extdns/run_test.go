package extdns

import (
	"net"
	"strconv"
	"testing"
	"time"

	"github.com/miekg/dns"
	"github.com/vpnforfriends/vff-smart-tv-gateway/internal/dnsserver"
	"github.com/vpnforfriends/vff-smart-tv-gateway/internal/policy"
)

func TestValidateRejectsPublicGatewayAndMissingAllow(t *testing.T) {
	base := Options{
		ListenIP:  "127.0.0.1",
		Port:      5353,
		AllowIP:   "203.0.113.10",
		GatewayIP: "192.168.0.144",
		Upstream:  "1.1.1.1",
		Domains:   []string{"youtube.com"},
	}
	if err := Validate(base); err != nil {
		t.Fatal(err)
	}
	bad := base
	bad.AllowIP = ""
	if err := Validate(bad); err == nil {
		t.Fatal("missing allow-ip must fail")
	}
	bad = base
	bad.GatewayIP = "8.8.8.8"
	if err := Validate(bad); err == nil {
		t.Fatal("public gateway-ip must fail")
	}
}

func TestExperimentalDNSAllowlistAndYouTubeAnswers(t *testing.T) {
	port := freePort(t)
	server := &dnsserver.Server{
		ListenIP:  net.ParseIP("127.0.0.1"),
		Port:      port,
		GatewayIP: net.ParseIP("192.168.0.144"),
		Upstream:  "1.1.1.1",
		Allow:     []net.IP{net.ParseIP("127.0.0.1")},
		Matcher:   policy.New([]string{"youtube.com", "googlevideo.com"}),
		VPNReady:  func() bool { return true },
		TTL:       30,
	}
	if err := server.Start(); err != nil {
		t.Fatal(err)
	}
	defer server.Stop()

	a := query(t, port, "www.youtube.com.", dns.TypeA)
	if len(a.Answer) != 1 {
		t.Fatalf("expected synthetic A, got %#v", a.Answer)
	}
	if a.Answer[0].(*dns.A).A.String() != "192.168.0.144" {
		t.Fatalf("unexpected A %v", a.Answer[0])
	}
	aaaa := query(t, port, "www.youtube.com.", dns.TypeAAAA)
	if aaaa.Rcode != dns.RcodeSuccess || len(aaaa.Answer) != 0 {
		t.Fatalf("expected NODATA AAAA, got %#v", aaaa)
	}
}

func query(t *testing.T, port int, name string, qtype uint16) *dns.Msg {
	t.Helper()
	client := &dns.Client{Net: "udp", Timeout: 2 * time.Second}
	msg := new(dns.Msg)
	msg.SetQuestion(name, qtype)
	resp, _, err := client.Exchange(msg, net.JoinHostPort("127.0.0.1", strconv.Itoa(port)))
	if err != nil {
		t.Fatal(err)
	}
	return resp
}

func freePort(t *testing.T) int {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	return ln.Addr().(*net.TCPAddr).Port
}
