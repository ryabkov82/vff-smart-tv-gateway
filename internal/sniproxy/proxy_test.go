package sniproxy

import (
	"crypto/tls"
	"io"
	"net"
	"strconv"
	"testing"
	"time"

	"github.com/vpnforfriends/vff-smart-tv-gateway/internal/policy"
	"github.com/vpnforfriends/vff-smart-tv-gateway/internal/tlshello"
)

func TestSelectedSNIForwardedAndForeignRejected(t *testing.T) {
	hello := captureHello(t, "www.youtube.com")
	got := make(chan []byte, 1)
	backend, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer backend.Close()
	go func() {
		c, err := backend.Accept()
		if err != nil {
			return
		}
		defer c.Close()
		_ = c.SetDeadline(time.Now().Add(2 * time.Second))
		buf := make([]byte, 4096)
		n, _ := c.Read(buf)
		got <- append([]byte(nil), buf[:n]...)
	}()

	port := freePort(t)
	p := &Proxy{
		ListenIP: net.ParseIP("127.0.0.1"),
		Port:     port,
		Allow:    []net.IP{net.ParseIP("127.0.0.1")},
		Matcher:  policy.New([]string{"youtube.com"}),
		Dial: func(host string, destPort int) (net.Conn, error) {
			if host != "www.youtube.com" || destPort != 443 {
				t.Errorf("unexpected dial %s:%d", host, destPort)
			}
			return net.Dial("tcp", backend.Addr().String())
		},
		VPNReady: func() bool { return true },
	}
	if err := p.Start(); err != nil {
		t.Fatal(err)
	}
	defer p.Stop()

	foreign := captureHello(t, "evil.test")
	c1, err := net.Dial("tcp", net.JoinHostPort("127.0.0.1", strconv.Itoa(port)))
	if err != nil {
		t.Fatal(err)
	}
	_, _ = c1.Write(foreign)
	_ = c1.SetDeadline(time.Now().Add(500 * time.Millisecond))
	buf := make([]byte, 16)
	_, _ = c1.Read(buf)
	_ = c1.Close()

	c2, err := net.Dial("tcp", net.JoinHostPort("127.0.0.1", strconv.Itoa(port)))
	if err != nil {
		t.Fatal(err)
	}
	defer c2.Close()
	if _, err := c2.Write(hello); err != nil {
		t.Fatal(err)
	}
	select {
	case raw := <-got:
		if _, sni, err := tlshello.ReadClientHello(&sliceReader{b: raw}); err != nil || sni != "www.youtube.com" {
			t.Fatalf("backend hello sni=%q err=%v", sni, err)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("selected hello was not forwarded")
	}
}

func TestAllowNetsAcceptsLanSource(t *testing.T) {
	hello := captureHello(t, "www.youtube.com")
	got := make(chan struct{}, 1)
	backend, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer backend.Close()
	go func() {
		c, err := backend.Accept()
		if err != nil {
			return
		}
		defer c.Close()
		got <- struct{}{}
		buf := make([]byte, 4096)
		_, _ = c.Read(buf)
	}()

	_, lan, err := net.ParseCIDR("127.0.0.0/8")
	if err != nil {
		t.Fatal(err)
	}
	port := freePort(t)
	p := &Proxy{
		ListenIP:  net.ParseIP("127.0.0.1"),
		Port:      port,
		AllowNets: []*net.IPNet{lan},
		Matcher:   policy.New([]string{"youtube.com"}),
		Dial: func(string, int) (net.Conn, error) {
			return net.Dial("tcp", backend.Addr().String())
		},
		VPNReady: func() bool { return true },
	}
	if err := p.Start(); err != nil {
		t.Fatal(err)
	}
	defer p.Stop()
	c, err := net.Dial("tcp", net.JoinHostPort("127.0.0.1", strconv.Itoa(port)))
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	if _, err := c.Write(hello); err != nil {
		t.Fatal(err)
	}
	select {
	case <-got:
	case <-time.After(2 * time.Second):
		t.Fatal("LAN prefix source was not forwarded")
	}
}

func TestRejectForeignSource(t *testing.T) {
	port := freePort(t)
	p := &Proxy{
		ListenIP: net.ParseIP("127.0.0.1"),
		Port:     port,
		Allow:    []net.IP{net.ParseIP("127.0.0.2")},
		Matcher:  policy.New([]string{"youtube.com"}),
		Dial: func(string, int) (net.Conn, error) {
			t.Fatal("must not dial for foreign source")
			return nil, io.EOF
		},
		VPNReady: func() bool { return true },
	}
	if err := p.Start(); err != nil {
		t.Fatal(err)
	}
	defer p.Stop()
	hello := captureHello(t, "www.youtube.com")
	c, err := net.Dial("tcp", net.JoinHostPort("127.0.0.1", strconv.Itoa(port)))
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	_, _ = c.Write(hello)
	_ = c.SetDeadline(time.Now().Add(500 * time.Millisecond))
	buf := make([]byte, 8)
	if _, err := c.Read(buf); err == nil {
		t.Fatal("expected closed connection")
	}
}

func TestStopClosesActiveRelay(t *testing.T) {
	hello := captureHello(t, "www.youtube.com")
	backend, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer backend.Close()
	accepted := make(chan net.Conn, 1)
	go func() {
		c, err := backend.Accept()
		if err != nil {
			return
		}
		accepted <- c
		buf := make([]byte, 4096)
		for {
			if _, err := c.Read(buf); err != nil {
				_ = c.Close()
				return
			}
		}
	}()

	port := freePort(t)
	p := &Proxy{
		ListenIP: net.ParseIP("127.0.0.1"),
		Port:     port,
		Allow:    []net.IP{net.ParseIP("127.0.0.1")},
		Matcher:  policy.New([]string{"youtube.com"}),
		Dial: func(string, int) (net.Conn, error) {
			return net.Dial("tcp", backend.Addr().String())
		},
		VPNReady: func() bool { return true },
		StopWait: 2 * time.Second,
	}
	if err := p.Start(); err != nil {
		t.Fatal(err)
	}

	client, err := net.Dial("tcp", net.JoinHostPort("127.0.0.1", strconv.Itoa(port)))
	if err != nil {
		t.Fatal(err)
	}
	defer client.Close()
	if _, err := client.Write(hello); err != nil {
		t.Fatal(err)
	}
	select {
	case <-accepted:
	case <-time.After(2 * time.Second):
		t.Fatal("backend did not accept relayed connection")
	}

	stopped := make(chan struct{})
	go func() {
		p.Stop()
		close(stopped)
	}()
	select {
	case <-stopped:
	case <-time.After(3 * time.Second):
		t.Fatal("Stop hung with an active relay")
	}
	_ = client.SetDeadline(time.Now().Add(500 * time.Millisecond))
	buf := make([]byte, 8)
	if _, err := client.Read(buf); err == nil {
		t.Fatal("client connection must close when proxy stops")
	}
}

func TestRejectWhenVPNDown(t *testing.T) {
	port := freePort(t)
	p := &Proxy{
		ListenIP: net.ParseIP("127.0.0.1"),
		Port:     port,
		Allow:    []net.IP{net.ParseIP("127.0.0.1")},
		Matcher:  policy.New([]string{"youtube.com"}),
		Dial: func(string, int) (net.Conn, error) {
			t.Fatal("must not dial when vpn is down")
			return nil, io.EOF
		},
		VPNReady: func() bool { return false },
	}
	if err := p.Start(); err != nil {
		t.Fatal(err)
	}
	defer p.Stop()
	hello := captureHello(t, "www.youtube.com")
	c, err := net.Dial("tcp", net.JoinHostPort("127.0.0.1", strconv.Itoa(port)))
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	_, _ = c.Write(hello)
	_ = c.SetDeadline(time.Now().Add(500 * time.Millisecond))
	buf := make([]byte, 8)
	if _, err := c.Read(buf); err == nil {
		t.Fatal("expected closed connection")
	}
}

func captureHello(t *testing.T, serverName string) []byte {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	done := make(chan []byte, 1)
	go func() {
		c, err := ln.Accept()
		if err != nil {
			done <- nil
			return
		}
		defer c.Close()
		_ = c.SetDeadline(time.Now().Add(2 * time.Second))
		buf := make([]byte, 4096)
		n, _ := c.Read(buf)
		done <- append([]byte(nil), buf[:n]...)
	}()
	c, err := net.Dial("tcp", ln.Addr().String())
	if err != nil {
		t.Fatal(err)
	}
	cli := tls.Client(c, &tls.Config{ServerName: serverName, InsecureSkipVerify: true})
	_ = cli.Handshake()
	_ = c.Close()
	raw := <-done
	if len(raw) == 0 {
		t.Fatal("no client hello")
	}
	return raw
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

type sliceReader struct{ b []byte }

func (s *sliceReader) Read(p []byte) (int, error) {
	if len(s.b) == 0 {
		return 0, io.EOF
	}
	n := copy(p, s.b)
	s.b = s.b[n:]
	return n, nil
}
