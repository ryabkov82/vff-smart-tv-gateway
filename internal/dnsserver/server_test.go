package dnsserver

import (
	"net"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/miekg/dns"
	"github.com/vpnforfriends/vff-smart-tv-gateway/internal/policy"
)

func TestSelectedNODATAAndAllowlist(t *testing.T) {
	up := startUpstream(t)
	port := freePort(t)
	s := &Server{
		ListenIP:  net.ParseIP("127.0.0.1"),
		Port:      port,
		GatewayIP: net.ParseIP("192.168.0.51"),
		Upstream:  up,
		Allow:     []net.IP{net.ParseIP("127.0.0.1")},
		Matcher:   policy.New([]string{"youtube.com"}),
		VPNReady:  func() bool { return true },
	}
	if err := s.Start(); err != nil {
		t.Fatal(err)
	}
	defer s.Stop()

	a := query(t, "udp", port, "www.youtube.com.", dns.TypeA)
	if len(a.Answer) != 1 {
		t.Fatalf("expected synthetic A, got %#v", a.Answer)
	}
	if a.Answer[0].(*dns.A).A.String() != "192.168.0.51" {
		t.Fatalf("unexpected A %v", a.Answer[0])
	}
	aaaa := query(t, "tcp", port, "www.youtube.com.", dns.TypeAAAA)
	if aaaa.Rcode != dns.RcodeSuccess || len(aaaa.Answer) != 0 {
		t.Fatalf("expected NODATA AAAA, got %#v", aaaa)
	}
	https := query(t, "udp", port, "youtube.com.", dns.TypeHTTPS)
	if https.Rcode != dns.RcodeSuccess || len(https.Answer) != 0 {
		t.Fatalf("expected NODATA HTTPS, got %#v", https)
	}
	fwd := query(t, "udp", port, "example.com.", dns.TypeA)
	if len(fwd.Answer) != 1 || fwd.Answer[0].(*dns.A).A.String() != "203.0.113.10" {
		t.Fatalf("expected forwarded answer, got %#v", fwd.Answer)
	}
	cname := query(t, "udp", port, "cname.example.com.", dns.TypeA)
	if len(cname.Answer) < 1 {
		t.Fatalf("expected forwarded CNAME chain, got %#v", cname.Answer)
	}
	if _, ok := cname.Answer[0].(*dns.CNAME); !ok {
		t.Fatalf("expected CNAME preserved, got %#v", cname.Answer)
	}

	s.Allow = []net.IP{net.ParseIP("127.0.0.2")}
	refused := query(t, "udp", port, "www.youtube.com.", dns.TypeA)
	if refused.Rcode != dns.RcodeRefused {
		t.Fatalf("foreign source must be refused, got %d", refused.Rcode)
	}
}

func TestStartFailsWhenUDPPortBusy(t *testing.T) {
	pc, err := net.ListenPacket("udp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer pc.Close()
	port := pc.LocalAddr().(*net.UDPAddr).Port
	s := &Server{
		ListenIP:  net.ParseIP("127.0.0.1"),
		Port:      port,
		GatewayIP: net.ParseIP("192.168.0.51"),
		Upstream:  "127.0.0.1:9",
		Allow:     []net.IP{net.ParseIP("127.0.0.1")},
		Matcher:   policy.New([]string{"youtube.com"}),
		VPNReady:  func() bool { return true },
	}
	if err := s.Start(); err == nil {
		s.Stop()
		t.Fatal("expected UDP bind conflict")
	}
	ln, err := net.Listen("tcp", net.JoinHostPort("127.0.0.1", strconv.Itoa(port)))
	if err != nil {
		t.Fatalf("TCP listener leaked after failed start: %v", err)
	}
	_ = ln.Close()
}

func TestFailClosedWhenVPNDown(t *testing.T) {
	port := freePort(t)
	s := &Server{
		ListenIP:  net.ParseIP("127.0.0.1"),
		Port:      port,
		GatewayIP: net.ParseIP("192.168.0.51"),
		Upstream:  "127.0.0.1:9",
		Allow:     []net.IP{net.ParseIP("127.0.0.1")},
		Matcher:   policy.New([]string{"youtube.com"}),
		VPNReady:  func() bool { return false },
	}
	if err := s.Start(); err != nil {
		t.Fatal(err)
	}
	defer s.Stop()
	resp := query(t, "udp", port, "youtube.com.", dns.TypeA)
	if resp.Rcode != dns.RcodeServerFailure {
		t.Fatalf("expected SERVFAIL, got %d", resp.Rcode)
	}
}

func startUpstream(t *testing.T) string {
	t.Helper()
	pc, err := net.ListenPacket("udp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	addr := pc.LocalAddr().String()
	srv := &dns.Server{PacketConn: pc, Handler: dns.HandlerFunc(func(w dns.ResponseWriter, r *dns.Msg) {
		m := new(dns.Msg)
		m.SetReply(r)
		if r.Question[0].Qtype == dns.TypeA && strings.Contains(r.Question[0].Name, "cname") {
			m.Answer = append(m.Answer, &dns.CNAME{
				Hdr:    dns.RR_Header{Name: r.Question[0].Name, Rrtype: dns.TypeCNAME, Class: dns.ClassINET, Ttl: 30},
				Target: "example.com.",
			})
		}
		m.Answer = append(m.Answer, &dns.A{
			Hdr: dns.RR_Header{Name: r.Question[0].Name, Rrtype: dns.TypeA, Class: dns.ClassINET, Ttl: 30},
			A:   net.ParseIP("203.0.113.10"),
		})
		_ = w.WriteMsg(m)
	})}
	go func() { _ = srv.ActivateAndServe() }()
	t.Cleanup(func() { _ = srv.Shutdown() })
	return addr
}

func query(t *testing.T, network string, port int, name string, qtype uint16) *dns.Msg {
	t.Helper()
	c := &dns.Client{Net: network, Timeout: 2 * time.Second}
	m := new(dns.Msg)
	m.SetQuestion(name, qtype)
	resp, _, err := c.Exchange(m, net.JoinHostPort("127.0.0.1", strconv.Itoa(port)))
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
