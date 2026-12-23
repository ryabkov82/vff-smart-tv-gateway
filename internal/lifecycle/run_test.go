package lifecycle

import (
	"net"
	"os"
	"path/filepath"
	"strconv"
	"testing"
	"time"

	"github.com/miekg/dns"
	"github.com/vpnforfriends/vff-smart-tv-gateway/internal/config"
	"github.com/vpnforfriends/vff-smart-tv-gateway/internal/core"
)

func freeTCPPort(t *testing.T) int {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	port := ln.Addr().(*net.TCPAddr).Port
	_ = ln.Close()
	return port
}

func xrayBin(t *testing.T) string {
	t.Helper()
	candidates := []string{os.Getenv("VFF_XRAY_BIN"), "/tmp/vff-mvp-tools/xray/linux/xray", "/tmp/vff-mvp-tools/xray/win/xray.exe"}
	for _, src := range candidates {
		if src == "" {
			continue
		}
		if _, err := os.Stat(src); err == nil {
			return src
		}
	}
	t.Skip("pinned xray binary is not available")
	return ""
}

func TestStartStopSyntheticCore(t *testing.T) {
	src := xrayBin(t)
	home := t.TempDir()
	if err := os.MkdirAll(config.CoreDir(home), 0o700); err != nil {
		t.Fatal(err)
	}
	bin, err := os.ReadFile(src)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(config.CoreDir(home), core.BinaryName()), bin, 0o700); err != nil {
		t.Fatal(err)
	}
	fixture, err := os.ReadFile(filepath.Join("..", "..", "testdata", "subscription", "vff-xray.json"))
	if err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(config.SecretDir(home), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(config.SecretDir(home), "subscription.json"), fixture, 0o600); err != nil {
		t.Fatal(err)
	}
	cfg := config.Default()
	cfg.LANIP = "127.0.0.1"
	cfg.TVIPs = []string{"127.0.0.1"}
	cfg.UpstreamDNS = "1.1.1.1"
	cfg.DNSPort = freeTCPPort(t)
	cfg.SNIPort = freeTCPPort(t)
	cfg.SOCKSPort = freeTCPPort(t)
	cfg.Domains = []string{"youtube.com"}
	cfg.ProfileIndex = 0
	cfg.ProfileName = "Demo xHTTP"
	rt, err := Start(home, cfg)
	if err != nil {
		t.Fatal(err)
	}
	if err := rt.Healthy(); err != nil {
		rt.Stop()
		t.Fatal(err)
	}
	rt.Stop()
	if err := rt.Healthy(); err == nil {
		t.Fatal("stopped runtime must not stay healthy")
	}
	if _, err := os.Stat(filepath.Join(config.RuntimeDir(home), "xray-runtime.json")); !os.IsNotExist(err) {
		t.Fatal("runtime secret config must be removed")
	}
}

func TestStartFailsWithoutCore(t *testing.T) {
	home := t.TempDir()
	fixture, err := os.ReadFile(filepath.Join("..", "..", "testdata", "subscription", "vff-xray.json"))
	if err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(config.SecretDir(home), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(config.SecretDir(home), "subscription.json"), fixture, 0o600); err != nil {
		t.Fatal(err)
	}
	cfg := config.Default()
	cfg.LANIP = "127.0.0.1"
	cfg.TVIPs = []string{"127.0.0.1"}
	cfg.UpstreamDNS = "1.1.1.1"
	cfg.DNSPort = 15353
	cfg.SNIPort = 18443
	cfg.SOCKSPort = 18781
	cfg.Domains = []string{"youtube.com"}
	cfg.ProfileIndex = 0
	if _, err := Start(home, cfg); err == nil {
		t.Fatal("expected missing core error")
	}
}

func TestUnexpectedCoreExitFailClosed(t *testing.T) {
	src := xrayBin(t)
	home := t.TempDir()
	if err := os.MkdirAll(config.CoreDir(home), 0o700); err != nil {
		t.Fatal(err)
	}
	bin, err := os.ReadFile(src)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(config.CoreDir(home), core.BinaryName()), bin, 0o700); err != nil {
		t.Fatal(err)
	}
	fixture, err := os.ReadFile(filepath.Join("..", "..", "testdata", "subscription", "vff-xray.json"))
	if err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(config.SecretDir(home), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(config.SecretDir(home), "subscription.json"), fixture, 0o600); err != nil {
		t.Fatal(err)
	}
	cfg := config.Default()
	cfg.LANIP = "127.0.0.1"
	cfg.TVIPs = []string{"127.0.0.1"}
	cfg.UpstreamDNS = "1.1.1.1"
	cfg.DNSPort = freeTCPPort(t)
	cfg.SNIPort = freeTCPPort(t)
	cfg.SOCKSPort = freeTCPPort(t)
	cfg.Domains = []string{"youtube.com"}
	cfg.ProfileIndex = 0
	cfg.ProfileName = "Demo xHTTP"
	rt, err := Start(home, cfg)
	if err != nil {
		t.Fatal(err)
	}
	defer rt.Stop()
	if !rt.Ready() {
		t.Fatal("expected ready after start")
	}
	if rt.core == nil || rt.core.Done() == nil {
		t.Fatal("core process missing")
	}
	rt.core.Kill()
	deadline := time.Now().Add(2 * time.Second)
	for rt.Ready() && time.Now().Before(deadline) {
		time.Sleep(20 * time.Millisecond)
	}
	if rt.Ready() {
		t.Fatal("readiness must drop after unexpected core exit")
	}
	selected := dnsQuery(t, cfg.DNSPort, "youtube.com.", dns.TypeA)
	if selected.Rcode != dns.RcodeServerFailure {
		t.Fatalf("selected domain must SERVFAIL, got %d", selected.Rcode)
	}
	fwd := dnsQuery(t, cfg.DNSPort, "example.com.", dns.TypeA)
	if fwd == nil {
		t.Fatal("ordinary DNS must continue after core exit")
	}
}

func dnsQuery(t *testing.T, port int, name string, qtype uint16) *dns.Msg {
	t.Helper()
	c := &dns.Client{Net: "udp", Timeout: 2 * time.Second}
	m := new(dns.Msg)
	m.SetQuestion(name, qtype)
	resp, _, err := c.Exchange(m, net.JoinHostPort("127.0.0.1", strconv.Itoa(port)))
	if err != nil {
		t.Fatal(err)
	}
	return resp
}
