package sniproxy

import (
	"io"
	"net"
	"strconv"
	"sync"
	"sync/atomic"
	"time"

	"github.com/vpnforfriends/vff-smart-tv-gateway/internal/policy"
	"github.com/vpnforfriends/vff-smart-tv-gateway/internal/tlshello"
)

type DialFunc func(host string, port int) (net.Conn, error)

type Proxy struct {
	ListenIP  net.IP
	Port      int
	Allow     []net.IP
	AllowNets []*net.IPNet
	Matcher   *policy.Matcher
	Dial      DialFunc
	VPNReady  func() bool
	MaxConns  int
	HelloWait time.Duration
	StopWait  time.Duration

	ln      net.Listener
	conns   atomic.Int32
	wg      sync.WaitGroup
	closing atomic.Bool
	mu      sync.Mutex
	active  map[net.Conn]struct{}
}

func (p *Proxy) Start() error {
	if p.MaxConns == 0 {
		p.MaxConns = 128
	}
	if p.HelloWait == 0 {
		p.HelloWait = 8 * time.Second
	}
	if p.StopWait == 0 {
		p.StopWait = 5 * time.Second
	}
	ln, err := net.Listen("tcp", net.JoinHostPort(p.ListenIP.String(), strconv.Itoa(p.Port)))
	if err != nil {
		return err
	}
	p.ln = ln
	p.wg.Add(1)
	go p.serve()
	return nil
}

func (p *Proxy) Stop() {
	p.closing.Store(true)
	if p.ln != nil {
		_ = p.ln.Close()
	}
	p.closeActive()
	done := make(chan struct{})
	go func() {
		p.wg.Wait()
		close(done)
	}()
	wait := p.StopWait
	if wait == 0 {
		wait = 5 * time.Second
	}
	select {
	case <-done:
	case <-time.After(wait):
		p.closeActive()
		select {
		case <-done:
		case <-time.After(wait):
		}
	}
}

func (p *Proxy) serve() {
	defer p.wg.Done()
	for {
		c, err := p.ln.Accept()
		if err != nil {
			if p.closing.Load() {
				return
			}
			continue
		}
		p.wg.Add(1)
		go func() {
			defer p.wg.Done()
			p.handle(c)
		}()
	}
}

func (p *Proxy) handle(client net.Conn) {
	if !p.track(client) {
		return
	}
	defer p.untrack(client)
	defer client.Close()
	src := ipOf(client.RemoteAddr())
	if !policy.AllowSource(p.Allow, p.AllowNets, src) {
		return
	}
	if p.conns.Add(1) > int32(p.MaxConns) {
		p.conns.Add(-1)
		return
	}
	defer p.conns.Add(-1)
	if p.VPNReady != nil && !p.VPNReady() {
		return
	}
	_ = client.SetDeadline(time.Now().Add(p.HelloWait))
	raw, sni, err := tlshello.ReadClientHello(client)
	if err != nil || !p.Matcher.Allowed(sni) {
		return
	}
	_ = client.SetDeadline(time.Time{})
	up, err := p.Dial(policy.Normalize(sni), 443)
	if err != nil {
		return
	}
	if !p.track(up) {
		return
	}
	defer p.untrack(up)
	defer up.Close()
	if p.closing.Load() {
		return
	}
	if _, err := up.Write(raw); err != nil {
		return
	}
	relay(client, up)
}

func (p *Proxy) track(c net.Conn) bool {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.closing.Load() {
		_ = c.Close()
		return false
	}
	if p.active == nil {
		p.active = make(map[net.Conn]struct{})
	}
	p.active[c] = struct{}{}
	return true
}

func (p *Proxy) untrack(c net.Conn) {
	p.mu.Lock()
	delete(p.active, c)
	p.mu.Unlock()
}

func (p *Proxy) closeActive() {
	p.mu.Lock()
	defer p.mu.Unlock()
	for c := range p.active {
		_ = c.Close()
	}
}

func relay(a, b net.Conn) {
	done := make(chan struct{}, 2)
	copyOnce := func(dst, src net.Conn) {
		_, _ = io.Copy(dst, src)
		if cw, ok := dst.(interface{ CloseWrite() error }); ok {
			_ = cw.CloseWrite()
		}
		done <- struct{}{}
	}
	go copyOnce(a, b)
	go copyOnce(b, a)
	<-done
	<-done
}

func ipOf(addr net.Addr) net.IP {
	host, _, err := net.SplitHostPort(addr.String())
	if err != nil {
		return nil
	}
	return net.ParseIP(host)
}
