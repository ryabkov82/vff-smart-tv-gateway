package engine

import (
	"crypto/tls"
	"encoding/json"
	"fmt"
	"net"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/vpnforfriends/vff-smart-tv-gateway/internal/config"
	"github.com/vpnforfriends/vff-smart-tv-gateway/internal/policy"
	"github.com/vpnforfriends/vff-smart-tv-gateway/internal/secret"
	"github.com/vpnforfriends/vff-smart-tv-gateway/internal/sniproxy"
	"github.com/vpnforfriends/vff-smart-tv-gateway/internal/socks"
	"github.com/vpnforfriends/vff-smart-tv-gateway/internal/subscription"
	"github.com/vpnforfriends/vff-smart-tv-gateway/internal/tlsroots"
	"github.com/vpnforfriends/vff-smart-tv-gateway/internal/xraycfg"
	xcore "github.com/xtls/xray-core/core"
	_ "github.com/xtls/xray-core/main/distro/all"
)

const (
	Version       = "0.1.0-alpha.1"
	socksPort     = 18780
	sniPort       = 443
	StateStopped  = "stopped"
	StateStarting = "starting"
	StateRunning  = "running"
	StateStopping = "stopping"
	StateError    = "error"
)

type Engine struct {
	home string

	mu      sync.Mutex
	state   string
	message string
	lanIP   string
	prefix  int
	core    *xcore.Instance
	sni     *sniproxy.Proxy
	socks   socks.Dialer
	ready   atomic.Bool
}

type Snapshot struct {
	State             string   `json:"state"`
	Message           string   `json:"message"`
	HasSubscription   bool     `json:"has_subscription"`
	SubscriptionState string   `json:"subscription_state"`
	SelectedIndex     int      `json:"selected_index"`
	SelectedName      string   `json:"selected_name"`
	SelectedTransport string   `json:"selected_transport"`
	LANIP             string   `json:"lan_ip"`
	PrefixLength      int      `json:"prefix_length"`
	SNIPort           int      `json:"sni_port"`
	CoreRunning       bool     `json:"core_running"`
	SNIListening      bool     `json:"sni_listening"`
	ExternalDNS       string   `json:"external_dns"`
	Domains           []string `json:"domains"`
	Version           string   `json:"version"`
}

type Server struct {
	Index     int    `json:"index"`
	Name      string `json:"name"`
	Transport string `json:"transport"`
}

type persisted struct {
	SelectedIndex int    `json:"selected_index"`
	SelectedName  string `json:"selected_name"`
	ExternalDNS   string `json:"external_dns"`
}

func New(home string) *Engine {
	return &Engine{home: home, state: StateStopped, prefix: 24}
}

func (e *Engine) Init() error {
	if strings.TrimSpace(e.home) == "" {
		return fmt.Errorf("home directory is required")
	}
	if err := os.MkdirAll(e.home, 0o700); err != nil {
		return err
	}
	if err := secret.Restrict(e.home); err != nil {
		return err
	}
	secretDir := config.SecretDir(e.home)
	if err := os.MkdirAll(secretDir, 0o700); err != nil {
		return err
	}
	if err := secret.Restrict(secretDir); err != nil {
		return err
	}
	_, err := secret.LoadOrCreateHWID(secretDir)
	return err
}

func (e *Engine) Snapshot() Snapshot {
	e.mu.Lock()
	defer e.mu.Unlock()
	return e.snapshotLocked()
}

func (e *Engine) snapshotLocked() Snapshot {
	cfg := e.loadPersisted()
	out := Snapshot{
		State:             e.state,
		Message:           e.message,
		SelectedIndex:     cfg.SelectedIndex,
		SelectedName:      cfg.SelectedName,
		LANIP:             e.lanIP,
		PrefixLength:      e.prefix,
		SNIPort:           sniPort,
		CoreRunning:       e.core != nil && e.core.IsRunning(),
		SNIListening:      e.sni != nil && e.ready.Load(),
		ExternalDNS:       cfg.ExternalDNS,
		Domains:           YouTubeDomains(),
		Version:           Version,
		SubscriptionState: "missing",
	}
	if _, err := secret.ReadFile(secret.CachePath(config.SecretDir(e.home))); err == nil {
		out.HasSubscription = true
		out.SubscriptionState = "imported"
	}
	if profiles, err := e.loadProfiles(); err == nil {
		if p, err := selectProfile(profiles, cfg); err == nil {
			out.SelectedIndex = p.Index
			out.SelectedName = p.Name
			out.SelectedTransport = p.Transport
		}
	}
	if out.State == StateRunning && (!out.CoreRunning || !out.SNIListening) {
		out.State = StateError
		if out.Message == "" {
			out.Message = "Слушающий сокет или VPN-ядро не запущены."
		}
	}
	return out
}

func (e *Engine) Import(rawURL string) (int, int, error) {
	return e.importURL(rawURL)
}

func (e *Engine) Refresh() (int, int, error) {
	b, err := secret.ReadFile(secret.URLPath(config.SecretDir(e.home)))
	if err != nil {
		return 0, 0, fmt.Errorf("сохранённая подписка не найдена")
	}
	return e.importURL(strings.TrimSpace(string(b)))
}

func (e *Engine) DeleteSubscription() error {
	e.mu.Lock()
	running := e.state == StateRunning || e.state == StateStarting || e.state == StateStopping
	e.mu.Unlock()
	if running {
		return fmt.Errorf("остановите шлюз перед удалением подписки")
	}
	dir := config.SecretDir(e.home)
	_ = os.Remove(secret.URLPath(dir))
	_ = os.Remove(secret.CachePath(dir))
	cfg := e.loadPersisted()
	cfg.SelectedIndex = -1
	cfg.SelectedName = ""
	return e.savePersisted(cfg)
}

func (e *Engine) importURL(rawURL string) (int, int, error) {
	rawURL = strings.TrimSpace(rawURL)
	if rawURL == "" {
		return 0, 0, fmt.Errorf("вставьте HTTPS URL подписки")
	}
	hwid, err := secret.LoadOrCreateHWID(config.SecretDir(e.home))
	if err != nil {
		return 0, 0, fmt.Errorf("не удалось сохранить идентификатор устройства")
	}
	res, err := subscription.Fetch(rawURL, hwid)
	if err != nil {
		return 0, 0, fmt.Errorf("%s", userError(err))
	}
	profiles, err := subscription.Parse(res.Body)
	if err != nil {
		return 0, 0, fmt.Errorf("%s", userError(err))
	}
	if err := secret.WriteFile(secret.CachePath(config.SecretDir(e.home)), res.Body); err != nil {
		return 0, 0, fmt.Errorf("не удалось сохранить кэш профилей")
	}
	if err := secret.WriteFile(secret.URLPath(config.SecretDir(e.home)), []byte(rawURL+"\n")); err != nil {
		return 0, 0, fmt.Errorf("не удалось сохранить подписку")
	}
	return len(profiles), len(subscription.Supported(profiles)), nil
}

func (e *Engine) Servers() ([]Server, error) {
	profiles, err := e.loadProfiles()
	if err != nil {
		return nil, err
	}
	out := make([]Server, 0, len(profiles))
	for _, p := range profiles {
		if !p.Supported {
			continue
		}
		out = append(out, Server{Index: p.Index, Name: p.Name, Transport: p.Transport})
	}
	return out, nil
}

func (e *Engine) Select(index int) error {
	e.mu.Lock()
	if e.state == StateRunning || e.state == StateStarting || e.state == StateStopping {
		e.mu.Unlock()
		return fmt.Errorf("сменить сервер можно только после остановки шлюза")
	}
	e.mu.Unlock()
	profiles, err := e.loadProfiles()
	if err != nil {
		return err
	}
	if index < 0 || index >= len(profiles) || !profiles[index].Supported {
		return fmt.Errorf("профиль недоступен")
	}
	cfg := e.loadPersisted()
	cfg.SelectedIndex = index
	cfg.SelectedName = profiles[index].Name
	return e.savePersisted(cfg)
}

func (e *Engine) SetExternalDNS(value string) error {
	cfg := e.loadPersisted()
	cfg.ExternalDNS = strings.TrimSpace(value)
	return e.savePersisted(cfg)
}

func (e *Engine) Start(lanIP string, prefix int) error {
	e.mu.Lock()
	if e.state == StateRunning || e.state == StateStarting {
		e.mu.Unlock()
		return fmt.Errorf("шлюз уже запускается или работает")
	}
	e.state = StateStarting
	e.message = "Запуск VPN-ядра и SNI-прокси..."
	e.lanIP = strings.TrimSpace(lanIP)
	if prefix > 0 && prefix <= 32 {
		e.prefix = prefix
	}
	e.mu.Unlock()

	if err := e.startLocked(); err != nil {
		e.Stop()
		e.mu.Lock()
		e.state = StateError
		e.message = userError(err)
		e.mu.Unlock()
		return fmt.Errorf("%s", userError(err))
	}
	e.mu.Lock()
	e.state = StateRunning
	e.message = "Шлюз работает. Это не подтверждает воспроизведение YouTube."
	e.mu.Unlock()
	return nil
}

func (e *Engine) startLocked() error {
	lan := policy.ParseIPv4(e.lanIP)
	if lan == nil || (!lan.IsPrivate() && !lan.IsLoopback()) {
		return fmt.Errorf("нужен физический Wi-Fi IPv4 шлюза")
	}
	profiles, err := e.loadProfiles()
	if err != nil {
		return err
	}
	prof, err := selectProfile(profiles, e.loadPersisted())
	if err != nil {
		return err
	}
	user, err := secret.RandomToken(8)
	if err != nil {
		return err
	}
	pass, err := secret.RandomToken(12)
	if err != nil {
		return err
	}
	raw, err := xraycfg.Build(xraycfg.Input{
		SOCKSPort: socksPort,
		SOCKSUser: user,
		SOCKSPass: pass,
		Outbound:  prof.Outbound,
	})
	if err != nil {
		return err
	}
	socksAddr := net.JoinHostPort("127.0.0.1", fmt.Sprintf("%d", socksPort))
	if err := portFree(socksAddr); err != nil {
		return err
	}
	inst, err := xcore.StartInstance("json", raw)
	if err != nil {
		return fmt.Errorf("vpn core start failed: %w", err)
	}
	if err := waitReady(socksAddr, 8*time.Second); err != nil {
		_ = inst.Close()
		return err
	}
	dialer := socks.Dialer{Proxy: socksAddr, User: user, Pass: pass}
	if err := probeHTTPS(dialer); err != nil {
		_ = inst.Close()
		return fmt.Errorf("vpn probe failed: %w", err)
	}

	_, network, err := net.ParseCIDR(fmt.Sprintf("%s/%d", lan.String(), e.prefix))
	if err != nil {
		_ = inst.Close()
		return fmt.Errorf("invalid wifi prefix")
	}
	sniAddr := net.JoinHostPort(lan.String(), fmt.Sprintf("%d", sniPort))
	if err := portFree(sniAddr); err != nil {
		_ = inst.Close()
		return err
	}
	proxy := &sniproxy.Proxy{
		ListenIP:  lan,
		Port:      sniPort,
		Allow:     []net.IP{lan},
		AllowNets: []*net.IPNet{network},
		Matcher:   policy.New(YouTubeDomains()),
		Dial:      dialer.DialTCP,
		VPNReady:  e.ready.Load,
	}
	e.ready.Store(true)
	if err := proxy.Start(); err != nil {
		e.ready.Store(false)
		_ = inst.Close()
		return fmt.Errorf("sni start failed: %w", err)
	}

	e.mu.Lock()
	e.core = inst
	e.sni = proxy
	e.socks = dialer
	e.mu.Unlock()
	return nil
}

func (e *Engine) Stop() error {
	e.mu.Lock()
	if e.state == StateStopped && e.core == nil && e.sni == nil {
		e.message = "Шлюз остановлен. Верните штатный DNS телевизора."
		e.mu.Unlock()
		return nil
	}
	e.state = StateStopping
	e.message = "Остановка шлюза..."
	sni := e.sni
	core := e.core
	e.sni = nil
	e.core = nil
	e.mu.Unlock()

	e.ready.Store(false)
	if sni != nil {
		sni.Stop()
	}
	if core != nil {
		_ = core.Close()
	}
	_ = os.RemoveAll(config.RuntimeDir(e.home))
	e.mu.Lock()
	e.state = StateStopped
	e.message = "Шлюз остановлен. Верните штатный DNS телевизора."
	e.mu.Unlock()
	return nil
}

func (e *Engine) Healthy() error {
	e.mu.Lock()
	defer e.mu.Unlock()
	if e.state != StateRunning {
		return fmt.Errorf("gateway is not running")
	}
	if e.core == nil || !e.core.IsRunning() {
		return fmt.Errorf("vpn core is not ready")
	}
	if e.sni == nil || !e.ready.Load() {
		return fmt.Errorf("sni listener unavailable")
	}
	if !localIPv4Present(e.lanIP) {
		return fmt.Errorf("lan interface unavailable")
	}
	conn, err := net.DialTimeout("tcp", net.JoinHostPort(e.lanIP, fmt.Sprintf("%d", sniPort)), 400*time.Millisecond)
	if err != nil {
		return fmt.Errorf("sni listener unavailable")
	}
	return conn.Close()
}

func (e *Engine) ProbeHTTPS() error {
	e.mu.Lock()
	dialer := e.socks
	ready := e.ready.Load()
	e.mu.Unlock()
	if !ready {
		return fmt.Errorf("vpn core is not ready")
	}
	return probeHTTPS(dialer)
}

func (e *Engine) loadProfiles() ([]subscription.Profile, error) {
	b, err := secret.ReadFile(secret.CachePath(config.SecretDir(e.home)))
	if err != nil {
		return nil, fmt.Errorf("сначала импортируйте подписку")
	}
	return subscription.Parse(b)
}

func (e *Engine) persistPath() string {
	return filepath.Join(e.home, "android-config.json")
}

func (e *Engine) loadPersisted() persisted {
	cfg := persisted{SelectedIndex: -1}
	b, err := os.ReadFile(e.persistPath())
	if err != nil {
		return cfg
	}
	_ = json.Unmarshal(b, &cfg)
	return cfg
}

func (e *Engine) savePersisted(cfg persisted) error {
	b, err := json.MarshalIndent(cfg, "", "  ")
	if err != nil {
		return err
	}
	tmp := e.persistPath() + ".tmp"
	if err := os.WriteFile(tmp, b, 0o600); err != nil {
		return err
	}
	if err := secret.ReplaceFile(tmp, e.persistPath()); err != nil {
		return err
	}
	return secret.Restrict(e.persistPath())
}

func selectProfile(profiles []subscription.Profile, cfg persisted) (subscription.Profile, error) {
	if cfg.SelectedName != "" {
		for _, p := range profiles {
			if p.Supported && p.Name == cfg.SelectedName {
				return p, nil
			}
		}
	}
	if cfg.SelectedIndex >= 0 && cfg.SelectedIndex < len(profiles) && profiles[cfg.SelectedIndex].Supported {
		return profiles[cfg.SelectedIndex], nil
	}
	return subscription.Profile{}, fmt.Errorf("no supported profile selected")
}

func probeHTTPS(dialer socks.Dialer) error {
	conn, err := dialer.DialTCP("www.google.com", 443)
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
	if n < 7 || string(buf[:7]) != "HTTP/1." {
		return fmt.Errorf("unexpected probe response")
	}
	return nil
}

func waitReady(addr string, timeout time.Duration) error {
	deadline := time.Now().Add(timeout)
	for time.Now().Before(deadline) {
		c, err := net.DialTimeout("tcp", addr, 200*time.Millisecond)
		if err == nil {
			c.Close()
			return nil
		}
		time.Sleep(100 * time.Millisecond)
	}
	return fmt.Errorf("xray socks is not ready")
}

func portFree(addr string) error {
	ln, err := net.Listen("tcp", addr)
	if err != nil {
		return fmt.Errorf("port busy: %s", addr)
	}
	return ln.Close()
}

func localIPv4Present(ip string) bool {
	want := policy.ParseIPv4(ip)
	if want == nil {
		return false
	}
	if runtime.GOOS == "android" {
		// Untrusted Android apps often cannot enumerate interfaces via netlink.
		// Binding an ephemeral port to the selected Wi-Fi IPv4 is the practical check.
		ln, err := net.Listen("tcp", net.JoinHostPort(want.String(), "0"))
		if err != nil {
			return false
		}
		_ = ln.Close()
		return true
	}
	ifaces, err := net.Interfaces()
	if err != nil {
		return false
	}
	for _, iface := range ifaces {
		if iface.Flags&net.FlagUp == 0 {
			continue
		}
		addrs, _ := iface.Addrs()
		for _, a := range addrs {
			var got net.IP
			switch v := a.(type) {
			case *net.IPNet:
				got = v.IP.To4()
			case *net.IPAddr:
				got = v.IP.To4()
			}
			if got != nil && got.Equal(want) {
				return true
			}
		}
	}
	return false
}

func userError(err error) string {
	if err == nil {
		return ""
	}
	msg := err.Error()
	low := strings.ToLower(msg)
	switch {
	case strings.Contains(low, "subscription url must be https"):
		return "URL подписки должен начинаться с https://"
	case strings.Contains(low, "subscription fetch failed"):
		return "Не удалось загрузить подписку. Проверьте сеть и URL."
	case strings.Contains(low, "subscription http 404"):
		return "Сервер подписки отклонил запрос. Проверьте URL или лимит устройств."
	case strings.Contains(low, "device limit"):
		return "Достигнут лимит устройств подписки."
	case strings.Contains(low, "hwid"):
		return "Не удалось подтвердить устройство для подписки."
	case strings.Contains(low, "no supported profile"):
		return "Выберите поддерживаемый VPN-сервер."
	case strings.Contains(low, "port busy"):
		return "Порт уже занят. Закройте приложение, которое его использует, и повторите."
	case strings.Contains(low, "permission denied") || strings.Contains(low, "access denied"):
		return "Операционная система запретила открыть TCP/443."
	case strings.Contains(low, "sni start failed"):
		return "Не удалось запустить SNI-прокси на TCP/443."
	case strings.Contains(low, "vpn core start failed"), strings.Contains(low, "xray socks is not ready"):
		return "VPN-ядро не запустилось."
	case strings.Contains(low, "vpn probe failed"):
		return "VPN-ядро запустилось, но контрольное HTTPS-соединение не удалось."
	default:
		return sanitize(msg)
	}
}

func sanitize(msg string) string {
	msg = strings.ReplaceAll(msg, "\n", " ")
	for {
		i := strings.Index(strings.ToLower(msg), "https://")
		if i < 0 {
			break
		}
		rest := msg[i+8:]
		end := len(rest)
		for j, r := range rest {
			if r == ' ' || r == '"' || r == '\'' {
				end = j
				break
			}
		}
		msg = msg[:i] + "<url>" + rest[end:]
	}
	if len(msg) > 240 {
		msg = msg[:240]
	}
	return msg
}

func Redact(s string) string {
	return sanitize(s)
}
