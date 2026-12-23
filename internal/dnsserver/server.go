package dnsserver

import (
	"fmt"
	"net"
	"strconv"
	"sync"
	"sync/atomic"
	"time"

	"github.com/miekg/dns"
	"github.com/vpnforfriends/vff-smart-tv-gateway/internal/policy"
)

type ReadyFunc func() bool

type Server struct {
	ListenIP    net.IP
	Port        int
	GatewayIP   net.IP
	Upstream    string
	Allow       []net.IP
	Matcher     *policy.Matcher
	VPNReady    ReadyFunc
	TTL         uint32
	MaxInflight int

	udp      *dns.Server
	tcp      *dns.Server
	inflight atomic.Int32
	mu       sync.Mutex
}

func (s *Server) Start() error {
	if s.TTL == 0 {
		s.TTL = 30
	}
	if s.MaxInflight == 0 {
		s.MaxInflight = 128
	}
	addr := net.JoinHostPort(s.ListenIP.String(), strconv.Itoa(s.Port))
	handler := dns.HandlerFunc(s.handle)
	udpStarted := make(chan struct{})
	tcpStarted := make(chan struct{})
	s.udp = &dns.Server{
		Addr:              addr,
		Net:               "udp",
		Handler:           handler,
		UDPSize:           1232,
		ReadTimeout:       3 * time.Second,
		WriteTimeout:      3 * time.Second,
		NotifyStartedFunc: func() { close(udpStarted) },
	}
	s.tcp = &dns.Server{
		Addr:              addr,
		Net:               "tcp",
		Handler:           handler,
		ReadTimeout:       5 * time.Second,
		WriteTimeout:      5 * time.Second,
		NotifyStartedFunc: func() { close(tcpStarted) },
	}
	errCh := make(chan error, 2)
	go func() { errCh <- s.udp.ListenAndServe() }()
	go func() { errCh <- s.tcp.ListenAndServe() }()
	udpOK, tcpOK := false, false
	deadline := time.After(2 * time.Second)
	for !udpOK || !tcpOK {
		select {
		case <-udpStarted:
			udpOK = true
			udpStarted = nil
		case <-tcpStarted:
			tcpOK = true
			tcpStarted = nil
		case err := <-errCh:
			s.Stop()
			if err != nil {
				return err
			}
			return fmt.Errorf("dns listener stopped during start")
		case <-deadline:
			s.Stop()
			return fmt.Errorf("dns listeners did not become ready")
		}
	}
	return nil
}

func (s *Server) Stop() {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.udp != nil {
		_ = s.udp.Shutdown()
	}
	if s.tcp != nil {
		_ = s.tcp.Shutdown()
	}
}

func (s *Server) handle(w dns.ResponseWriter, req *dns.Msg) {
	if s.inflight.Add(1) > int32(s.MaxInflight) {
		s.inflight.Add(-1)
		return
	}
	defer s.inflight.Add(-1)

	src := remoteIP(w.RemoteAddr())
	if !policy.AllowIP(s.Allow, src) {
		m := new(dns.Msg)
		m.SetRcode(req, dns.RcodeRefused)
		_ = w.WriteMsg(m)
		return
	}
	if req == nil || len(req.Question) == 0 {
		return
	}
	q := req.Question[0]
	name := policy.Normalize(q.Name)
	if s.Matcher.Allowed(name) {
		_ = w.WriteMsg(s.selected(req, q))
		return
	}
	resp, err := s.forward(req, w.RemoteAddr().Network())
	if err != nil {
		m := new(dns.Msg)
		m.SetRcode(req, dns.RcodeServerFailure)
		_ = w.WriteMsg(m)
		return
	}
	_ = w.WriteMsg(resp)
}

func (s *Server) selected(req *dns.Msg, q dns.Question) *dns.Msg {
	m := new(dns.Msg)
	m.SetReply(req)
	m.Authoritative = true
	m.RecursionAvailable = true
	if s.VPNReady != nil && !s.VPNReady() {
		m.Rcode = dns.RcodeServerFailure
		return m
	}
	switch q.Qtype {
	case dns.TypeA:
		m.Answer = append(m.Answer, &dns.A{
			Hdr: dns.RR_Header{Name: q.Name, Rrtype: dns.TypeA, Class: dns.ClassINET, Ttl: s.TTL},
			A:   s.GatewayIP.To4(),
		})
	case dns.TypeAAAA, dns.TypeHTTPS, dns.TypeSVCB:
		// NODATA
	default:
		// Other selected types stay empty NOERROR to avoid leaking real answers.
	}
	return m
}

func (s *Server) forward(req *dns.Msg, network string) (*dns.Msg, error) {
	client := &dns.Client{Net: "udp", Timeout: 3 * time.Second}
	up := upstreamAddr(s.Upstream)
	resp, _, err := client.Exchange(req, up)
	if err != nil {
		return nil, err
	}
	if resp != nil && resp.Truncated {
		tcp := &dns.Client{Net: "tcp", Timeout: 4 * time.Second}
		resp, _, err = tcp.Exchange(req, up)
	}
	_ = network
	return resp, err
}

func upstreamAddr(upstream string) string {
	if _, _, err := net.SplitHostPort(upstream); err == nil {
		return upstream
	}
	return net.JoinHostPort(upstream, "53")
}

func remoteIP(addr net.Addr) net.IP {
	if addr == nil {
		return nil
	}
	host, _, err := net.SplitHostPort(addr.String())
	if err != nil {
		return net.ParseIP(addr.String())
	}
	return net.ParseIP(host)
}
