package app

import (
	"encoding/json"
	"net"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/vpnforfriends/vff-smart-tv-gateway/internal/config"
	"github.com/vpnforfriends/vff-smart-tv-gateway/internal/core"
	"github.com/vpnforfriends/vff-smart-tv-gateway/internal/secret"
)

func TestSetupPersistsAndHidesSecrets(t *testing.T) {
	home := t.TempDir()
	installCore(t, home)
	svc := New(home)
	if err := svc.SaveSetup(SetupInput{
		LANIP:       "192.168.0.51",
		TVIPs:       []string{"192.168.0.20", "192.168.0.21"},
		UpstreamDNS: "192.168.0.1",
		DNSPort:     15363,
		SNIPort:     18453,
		SOCKSPort:   18791,
	}); err != nil {
		t.Fatal(err)
	}
	cfg, err := config.Load(home)
	if err != nil {
		t.Fatal(err)
	}
	if cfg.LANIP != "192.168.0.51" || len(cfg.TVIPs) != 2 || len(cfg.Domains) == 0 {
		t.Fatalf("saved config: %+v", cfg)
	}
	snap := svc.Snapshot()
	raw, _ := json.Marshal(snap)
	if strings.Contains(strings.ToLower(string(raw)), "http") || strings.Contains(string(raw), "hwid") {
		t.Fatalf("snapshot leaked secret fields: %s", raw)
	}
	if snap.NeedsSetup != true {
		t.Fatal("subscription is still required")
	}
	if snap.SubscriptionState != SubMissing {
		t.Fatalf("subscription state: %s", snap.SubscriptionState)
	}
}

func TestSaveSetupKeepsHWIDAndSubscription(t *testing.T) {
	home := preparedHome(t)
	svc := New(home)
	hwidPath := secret.HWIDPath(config.SecretDir(home))
	before, err := os.ReadFile(hwidPath)
	if err != nil {
		t.Fatal(err)
	}
	cacheBefore, err := os.ReadFile(secret.CachePath(config.SecretDir(home)))
	if err != nil {
		t.Fatal(err)
	}
	if err := svc.SaveSetup(SetupInput{
		LANIP:       "127.0.0.1",
		TVIPs:       []string{"127.0.0.1", "127.0.0.2"},
		UpstreamDNS: "1.1.1.1",
	}); err != nil {
		t.Fatal(err)
	}
	after, err := os.ReadFile(hwidPath)
	if err != nil {
		t.Fatal(err)
	}
	if string(before) != string(after) {
		t.Fatal("network save must not rotate HWID")
	}
	cacheAfter, err := os.ReadFile(secret.CachePath(config.SecretDir(home)))
	if err != nil {
		t.Fatal(err)
	}
	if string(cacheBefore) != string(cacheAfter) {
		t.Fatal("network save must not change subscription cache")
	}
	snap := svc.Snapshot()
	if snap.NeedsSetup || !snap.HasSubscription || snap.SubscriptionState != SubImported {
		t.Fatalf("snapshot after network save: %+v", snap)
	}
	if len(snap.TVIPs) != 2 {
		t.Fatalf("tv ips: %+v", snap.TVIPs)
	}
	raw, _ := json.Marshal(snap)
	if strings.Contains(strings.ToLower(string(raw)), "http") || strings.Contains(string(raw), "hwid") {
		t.Fatalf("snapshot leaked secret fields: %s", raw)
	}
}

func TestRefreshFailureKeepsCacheAndHidesURL(t *testing.T) {
	home := preparedHome(t)
	svc := New(home)
	urlPath := secret.URLPath(config.SecretDir(home))
	cachePath := secret.CachePath(config.SecretDir(home))
	savedURL := "https://127.0.0.1:1/subscription-secret"
	if err := os.WriteFile(urlPath, []byte(savedURL+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	cacheBefore, err := os.ReadFile(cachePath)
	if err != nil {
		t.Fatal(err)
	}
	_, err = svc.Refresh()
	if err == nil {
		t.Fatal("expected refresh failure")
	}
	if strings.Contains(err.Error(), "127.0.0.1") || strings.Contains(err.Error(), "subscription-secret") {
		t.Fatalf("error echoed url: %v", err)
	}
	cacheAfter, err := os.ReadFile(cachePath)
	if err != nil {
		t.Fatal(err)
	}
	if string(cacheBefore) != string(cacheAfter) {
		t.Fatal("failed refresh must keep previous cache")
	}
	urlAfter, err := os.ReadFile(urlPath)
	if err != nil {
		t.Fatal(err)
	}
	if strings.TrimSpace(string(urlAfter)) != savedURL {
		t.Fatal("failed refresh must keep saved URL")
	}
	snap := svc.Snapshot()
	if snap.SubscriptionState != SubUpdateError || !snap.HasSubscription {
		t.Fatalf("expected update error with cache: %+v", snap)
	}
	raw, _ := json.Marshal(snap)
	if strings.Contains(string(raw), savedURL) || strings.Contains(string(raw), "subscription-secret") {
		t.Fatalf("snapshot leaked url: %s", raw)
	}
}

func TestReplaceFailureKeepsCache(t *testing.T) {
	home := preparedHome(t)
	svc := New(home)
	cachePath := secret.CachePath(config.SecretDir(home))
	cacheBefore, err := os.ReadFile(cachePath)
	if err != nil {
		t.Fatal(err)
	}
	_, err = svc.Import("https://127.0.0.1:1/replacement-secret")
	if err == nil {
		t.Fatal("expected replace failure")
	}
	if strings.Contains(err.Error(), "replacement-secret") {
		t.Fatalf("error echoed url: %v", err)
	}
	cacheAfter, err := os.ReadFile(cachePath)
	if err != nil {
		t.Fatal(err)
	}
	if string(cacheBefore) != string(cacheAfter) {
		t.Fatal("failed replace must keep previous cache")
	}
	if svc.Snapshot().SubscriptionState != SubUpdateError {
		t.Fatalf("state: %+v", svc.Snapshot())
	}
}

func TestServersIncludeBothTransports(t *testing.T) {
	home := preparedHome(t)
	svc := New(home)
	servers, err := svc.Servers()
	if err != nil {
		t.Fatal(err)
	}
	var xhttp, hy2 bool
	for _, s := range servers {
		if s.Transport == "vless-xhttp" {
			xhttp = true
		}
		if s.Transport == "hysteria2" {
			hy2 = true
		}
		raw, _ := json.Marshal(s)
		if strings.Contains(string(raw), "edge.example.test") || strings.Contains(string(raw), "00000000-") {
			t.Fatalf("server leaked outbound: %s", raw)
		}
	}
	if !xhttp || !hy2 {
		t.Fatalf("servers: %+v", servers)
	}
	if err := svc.Select(0); err != nil {
		t.Fatal(err)
	}
	if err := svc.Select(1); err != nil {
		t.Fatal(err)
	}
	snap := svc.Snapshot()
	if snap.SelectedTransport != "hysteria2" {
		t.Fatalf("selected: %+v", snap)
	}
}

func TestImportRejectsNonHTTPSAndDoesNotEchoURL(t *testing.T) {
	svc := New(t.TempDir())
	_, err := svc.Import("http://example.test/sub")
	if err == nil {
		t.Fatal("expected https rejection")
	}
	if strings.Contains(err.Error(), "example.test") {
		t.Fatalf("error echoed host: %v", err)
	}
}

func TestStartStopRestartAndUnexpectedCoreExit(t *testing.T) {
	home := preparedHome(t)
	svc := New(home)
	if err := svc.Select(0); err != nil {
		t.Fatal(err)
	}
	if err := svc.Start(); err != nil {
		t.Fatal(err)
	}
	if snap := svc.Snapshot(); snap.State != StateRunning {
		t.Fatalf("state after start: %+v", snap)
	}
	if err := svc.Select(1); err == nil {
		t.Fatal("server change must wait until stop")
	}
	if err := svc.Stop(); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(config.RuntimeDir(home), "xray-runtime.json")); !os.IsNotExist(err) {
		t.Fatal("runtime config must be removed")
	}
	if err := svc.Start(); err != nil {
		t.Fatal(err)
	}
	svc.mu.Lock()
	rt := svc.rt
	svc.mu.Unlock()
	if rt == nil {
		t.Fatal("runtime missing")
	}
	rt.KillCore()
	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		if svc.Snapshot().State == StateError {
			break
		}
		time.Sleep(50 * time.Millisecond)
	}
	snap := svc.Snapshot()
	if snap.State != StateError || !strings.Contains(snap.Message, "неожиданно") {
		t.Fatalf("expected core error, got %+v", snap)
	}
	if err := svc.Stop(); err != nil {
		t.Fatal(err)
	}
	if svc.Snapshot().State != StateStopped {
		t.Fatal("stop after error")
	}
}

func TestStartPortConflict(t *testing.T) {
	home := preparedHome(t)
	svc := New(home)
	if err := svc.Select(0); err != nil {
		t.Fatal(err)
	}
	cfg, err := config.Load(home)
	if err != nil {
		t.Fatal(err)
	}
	ln, err := net.Listen("tcp", net.JoinHostPort("127.0.0.1", strconv.Itoa(cfg.SNIPort)))
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	if err := svc.Start(); err == nil {
		svc.Stop()
		t.Fatal("expected port conflict")
	}
	if svc.Snapshot().State != StateError {
		t.Fatalf("state: %+v", svc.Snapshot())
	}
}

func TestUserErrorRedactsURL(t *testing.T) {
	msg := UserError(errString("subscription fetch failed: Get https://secret.example/path"))
	if strings.Contains(msg, "secret.example") {
		t.Fatalf("leaked url: %s", msg)
	}
}

type errString string

func (e errString) Error() string { return string(e) }

func preparedHome(t *testing.T) string {
	t.Helper()
	home := t.TempDir()
	installCore(t, home)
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
	svc := New(home)
	dnsPort, sniPort, socksPort := freePorts(t)
	if err := svc.SaveSetup(SetupInput{
		LANIP:       "127.0.0.1",
		TVIPs:       []string{"127.0.0.1"},
		UpstreamDNS: "1.1.1.1",
		DNSPort:     dnsPort,
		SNIPort:     sniPort,
		SOCKSPort:   socksPort,
	}); err != nil {
		t.Fatal(err)
	}
	return home
}

func freePorts(t *testing.T) (int, int, int) {
	t.Helper()
	return freeTCPPort(t), freeTCPPort(t), freeTCPPort(t)
}

func freeTCPPort(t *testing.T) int {
	t.Helper()
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	port := ln.Addr().(*net.TCPAddr).Port
	_ = ln.Close()
	pc, err := net.ListenPacket("udp", net.JoinHostPort("127.0.0.1", strconv.Itoa(port)))
	if err != nil {
		return freeTCPPort(t)
	}
	_ = pc.Close()
	return port
}

func installCore(t *testing.T, home string) {
	t.Helper()
	src := xrayFixture(t)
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
}

func xrayFixture(t *testing.T) string {
	t.Helper()
	candidates := []string{
		os.Getenv("VFF_TEST_XRAY"),
		"/tmp/vff-mvp-tools/xray/linux/xray",
		"/tmp/vff-mvp-tools/xray/windows/xray.exe",
		filepath.Join(os.Getenv("HOME"), ".cache", "vff-xray"),
	}
	for _, c := range candidates {
		if c == "" {
			continue
		}
		if st, err := os.Stat(c); err == nil && !st.IsDir() {
			return c
		}
	}
	t.Skip("pinned xray binary is not available")
	return ""
}
