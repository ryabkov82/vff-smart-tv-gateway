package lifecycle

import (
	"crypto/tls"
	"fmt"
	"net"
	"os"
	"sync/atomic"
	"time"

	"github.com/vpnforfriends/vff-smart-tv-gateway/internal/config"
	"github.com/vpnforfriends/vff-smart-tv-gateway/internal/core"
	"github.com/vpnforfriends/vff-smart-tv-gateway/internal/dnsserver"
	"github.com/vpnforfriends/vff-smart-tv-gateway/internal/policy"
	"github.com/vpnforfriends/vff-smart-tv-gateway/internal/secret"
	"github.com/vpnforfriends/vff-smart-tv-gateway/internal/sniproxy"
	"github.com/vpnforfriends/vff-smart-tv-gateway/internal/socks"
	"github.com/vpnforfriends/vff-smart-tv-gateway/internal/subscription"
	"github.com/vpnforfriends/vff-smart-tv-gateway/internal/tlsroots"
	"github.com/vpnforfriends/vff-smart-tv-gateway/internal/xraycfg"
)

type Runtime struct {
	cfg     config.Config
	home    string
	core    *core.Process
	dns     *dnsserver.Server
	sni     *sniproxy.Proxy
	ready   atomic.Bool
	socks   socks.Dialer
	profile subscription.Profile
}

func Start(home string, cfg config.Config) (*Runtime, error) {
	rt, err := StartTransport(home, cfg)
	if err != nil {
		return nil, err
	}
	dnsAddr := net.JoinHostPort(cfg.LANIP, fmt.Sprintf("%d", cfg.DNSPort))
	sniAddr := net.JoinHostPort(cfg.LANIP, fmt.Sprintf("%d", cfg.SNIPort))
	if err := core.PortFree(dnsAddr); err != nil {
		rt.Stop()
		return nil, err
	}
	if pc, err := net.ListenPacket("udp", dnsAddr); err != nil {
		rt.Stop()
		return nil, fmt.Errorf("port busy: %s", dnsAddr)
	} else {
		_ = pc.Close()
	}
	if err := core.PortFree(sniAddr); err != nil {
		rt.Stop()
		return nil, err
	}

	rt.dns = &dnsserver.Server{
		ListenIP:  policy.ParseIPv4(cfg.LANIP),
		Port:      cfg.DNSPort,
		GatewayIP: policy.ParseIPv4(cfg.LANIP),
		Upstream:  cfg.UpstreamDNS,
		Allow:     cfg.AllowIPs(),
		Matcher:   policy.New(cfg.Domains),
		VPNReady:  rt.ready.Load,
	}
	if err := rt.dns.Start(); err != nil {
		rt.Stop()
		return nil, fmt.Errorf("dns start failed: %w", err)
	}
	rt.sni = &sniproxy.Proxy{
		ListenIP: policy.ParseIPv4(cfg.LANIP),
		Port:     cfg.SNIPort,
		Allow:    cfg.AllowIPs(),
		Matcher:  policy.New(cfg.Domains),
		Dial:     rt.socks.DialTCP,
		VPNReady: rt.ready.Load,
	}
	if err := rt.sni.Start(); err != nil {
		rt.Stop()
		return nil, fmt.Errorf("sni start failed: %w", err)
	}
	return rt, nil
}

func StartTransport(home string, cfg config.Config) (*Runtime, error) {
	if err := cfg.Validate(); err != nil {
		return nil, err
	}
	cache, err := secret.ReadFile(secret.CachePath(config.SecretDir(home)))
	if err != nil {
		return nil, fmt.Errorf("subscription cache missing; run import first")
	}
	profiles, err := subscription.Parse(cache)
	if err != nil {
		return nil, err
	}
	prof, err := selectProfile(profiles, cfg)
	if err != nil {
		return nil, err
	}
	bin, err := core.FindBinary(config.CoreDir(home))
	if err != nil {
		return nil, err
	}
	user, err := secret.RandomToken(8)
	if err != nil {
		return nil, err
	}
	pass, err := secret.RandomToken(12)
	if err != nil {
		return nil, err
	}
	raw, err := xraycfg.Build(xraycfg.Input{
		SOCKSPort: cfg.SOCKSPort,
		SOCKSUser: user,
		SOCKSPass: pass,
		Outbound:  prof.Outbound,
	})
	if err != nil {
		return nil, err
	}
	socksAddr := net.JoinHostPort("127.0.0.1", fmt.Sprintf("%d", cfg.SOCKSPort))
	if err := core.PortFree(socksAddr); err != nil {
		return nil, err
	}
	rt := &Runtime{cfg: cfg, home: home, profile: prof}
	proc, err := core.Start(bin, config.RuntimeDir(home), raw, socksAddr)
	if err != nil {
		return nil, err
	}
	rt.core = proc
	rt.socks = socks.Dialer{Proxy: socksAddr, User: user, Pass: pass}
	rt.ready.Store(true)
	go rt.watchCore()
	return rt, nil
}

func (r *Runtime) watchCore() {
	if r == nil || r.core == nil {
		return
	}
	<-r.core.Done()
	r.ready.Store(false)
}

func (r *Runtime) Ready() bool {
	return r != nil && r.ready.Load()
}

func (r *Runtime) KillCore() {
	if r != nil && r.core != nil {
		r.core.Kill()
	}
}

func (r *Runtime) Stop() {
	if r == nil {
		return
	}
	r.ready.Store(false)
	if r.sni != nil {
		r.sni.Stop()
	}
	if r.dns != nil {
		r.dns.Stop()
	}
	if r.core != nil {
		_ = r.core.Stop()
	}
	_ = os.RemoveAll(config.RuntimeDir(r.home))
}

func (r *Runtime) Profile() subscription.Profile { return r.profile }

func (r *Runtime) ProbeHTTPS() error {
	conn, err := r.socks.DialTCP("www.google.com", 443)
	if err != nil {
		return err
	}
	defer conn.Close()
	_ = conn.SetDeadline(time.Now().Add(15 * time.Second))
	tlsCfg, err := tlsroots.Config("www.google.com")
	if err != nil {
		return err
	}
	tlsConn := tls.Client(conn, tlsCfg)
	if err := tlsConn.Handshake(); err != nil {
		return err
	}
	if _, err := tlsConn.Write([]byte("GET /generate_204 HTTP/1.1\r\nHost: www.google.com\r\nConnection: close\r\n\r\n")); err != nil {
		return err
	}
	buf := make([]byte, 64)
	n, err := tlsConn.Read(buf)
	if n == 0 && err != nil {
		return err
	}
	if !bytesHasPrefix(buf[:n], []byte("HTTP/1.")) {
		return fmt.Errorf("unexpected probe response")
	}
	return nil
}

func bytesHasPrefix(b, prefix []byte) bool {
	return len(b) >= len(prefix) && string(b[:len(prefix)]) == string(prefix)
}

func selectProfile(profiles []subscription.Profile, cfg config.Config) (subscription.Profile, error) {
	if cfg.ProfileName != "" {
		for _, p := range profiles {
			if p.Supported && p.Name == cfg.ProfileName {
				return p, nil
			}
		}
	}
	if cfg.ProfileIndex >= 0 && cfg.ProfileIndex < len(profiles) && profiles[cfg.ProfileIndex].Supported {
		return profiles[cfg.ProfileIndex], nil
	}
	return subscription.Profile{}, fmt.Errorf("no supported profile selected")
}
