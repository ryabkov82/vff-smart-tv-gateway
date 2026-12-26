package engine

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/vpnforfriends/vff-smart-tv-gateway/internal/config"
	"github.com/vpnforfriends/vff-smart-tv-gateway/internal/secret"
	"github.com/vpnforfriends/vff-smart-tv-gateway/internal/subscription"
	"github.com/vpnforfriends/vff-smart-tv-gateway/internal/xraycfg"
)

func TestYouTubeDomainsMatchWindowsProfile(t *testing.T) {
	got := YouTubeDomains()
	want := []string{"youtube.com", "youtu.be", "youtube-nocookie.com", "youtubekids.com", "googlevideo.com", "ytimg.com", "ggpht.com", "youtubei.googleapis.com"}
	if len(got) != len(want) {
		t.Fatalf("got %v", got)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("got %v want %v", got, want)
		}
	}
}

func TestParseFixtureSelectsSupportedTransports(t *testing.T) {
	body, err := os.ReadFile(filepath.Join("..", "..", "..", "..", "testdata", "subscription", "vff-xray.json"))
	if err != nil {
		t.Fatal(err)
	}
	profiles, err := subscription.Parse(body)
	if err != nil {
		t.Fatal(err)
	}
	supported := subscription.Supported(profiles)
	if len(supported) != 2 {
		t.Fatalf("supported=%d", len(supported))
	}
	if supported[0].Transport != "vless-xhttp" || supported[1].Transport != "hysteria2" {
		t.Fatalf("unexpected transports %#v", supported)
	}
	raw, err := xraycfg.Build(xraycfg.Input{
		SOCKSPort: 18780,
		SOCKSUser: "u",
		SOCKSPass: "p",
		Outbound:  supported[0].Outbound,
	})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(raw), `"listen": "127.0.0.1"`) {
		t.Fatal("socks must stay on loopback")
	}
}

func TestImportRequiresHTTPSAndDoesNotKeepFailedCache(t *testing.T) {
	home := t.TempDir()
	e := New(home)
	if err := e.Init(); err != nil {
		t.Fatal(err)
	}
	if _, _, err := e.Import("http://example.test/sub"); err == nil {
		t.Fatal("http url must be rejected")
	}
	if e.Snapshot().HasSubscription {
		t.Fatal("failed import must not create a subscription")
	}
}

func TestSelectAndDeleteSubscription(t *testing.T) {
	home := t.TempDir()
	e := New(home)
	if err := e.Init(); err != nil {
		t.Fatal(err)
	}
	body, err := os.ReadFile(filepath.Join("..", "..", "..", "..", "testdata", "subscription", "vff-xray.json"))
	if err != nil {
		t.Fatal(err)
	}
	if err := secret.WriteFile(secret.CachePath(config.SecretDir(home)), body); err != nil {
		t.Fatal(err)
	}
	if err := secret.WriteFile(secret.URLPath(config.SecretDir(home)), []byte("https://example.test/sub\n")); err != nil {
		t.Fatal(err)
	}
	servers, err := e.Servers()
	if err != nil {
		t.Fatal(err)
	}
	if len(servers) != 2 {
		t.Fatalf("servers=%d", len(servers))
	}
	if err := e.Select(servers[1].Index); err != nil {
		t.Fatal(err)
	}
	snap := e.Snapshot()
	if snap.SelectedTransport != "hysteria2" {
		t.Fatalf("selected %#v", snap)
	}
	if err := e.DeleteSubscription(); err != nil {
		t.Fatal(err)
	}
	if e.Snapshot().HasSubscription {
		t.Fatal("subscription must be removed")
	}
}

func TestRedactHidesSubscriptionURL(t *testing.T) {
	got := Redact("fetch https://example.test/secret-token failed")
	if strings.Contains(got, "secret-token") || strings.Contains(got, "https://example.test") {
		t.Fatalf("secret leaked: %s", got)
	}
}

func TestUserErrorClassification(t *testing.T) {
	cases := map[string]string{
		"port busy: 10.0.0.2:443": "Порт уже занят",
		"permission denied":       "запретила открыть TCP/443",
		"нужен физический Wi-Fi IPv4 шлюза": "Wi-Fi",
		"vpn core start failed: boom":       "VPN-ядро не запустилось",
		"vpn probe failed: timeout":         "контрольное HTTPS-соединение не удалось",
		"sni start failed: listen tcp":      "SNI-прокси",
	}
	for in, want := range cases {
		got := userError(fmtError(in))
		if !strings.Contains(got, want) {
			t.Fatalf("%q -> %q, want substring %q", in, got, want)
		}
		if strings.Contains(got, "https://") {
			t.Fatalf("secret leaked in %q", got)
		}
	}
}

type fmtError string

func (e fmtError) Error() string { return string(e) }

func TestStartRequiresLanAndProfile(t *testing.T) {
	home := t.TempDir()
	e := New(home)
	if err := e.Init(); err != nil {
		t.Fatal(err)
	}
	if err := e.Start("192.168.0.10", 24); err == nil {
		t.Fatal("start without subscription must fail")
	}
	snap := e.Snapshot()
	if snap.State != StateError {
		t.Fatalf("state=%s", snap.State)
	}
	if snap.Message == "" {
		t.Fatal("failed start must keep a diagnostic message")
	}
	if err := e.Stop(); err != nil {
		t.Fatal(err)
	}
}
