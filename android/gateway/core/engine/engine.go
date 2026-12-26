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
	Version       = "0.1.0-alpha.2"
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

	mu         sync.Mutex
	state      string
	message    string
	lanIP      string
	prefix     int
	core       *xcore.Instance
	sni        *sniproxy.Proxy
	socks      socks.Dialer
	ready      atomic.Bool
	startGen   atomic.Uint64
	vpnReady   atomic.Bool
	vpnFails   int
	vpnMessage string
}

var startHold <-chan struct{}

var errStartCancelled = fmt.Errorf("запуск отменён")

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
	VPNReady          bool     `json:"vpn_ready"`
	VPNMessage        string   `json:"vpn_message"`
	ConfigLocked      bool     `json:"config_locked"`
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
		VPNReady:          e.vpnReady.Load(),
		VPNMessage:        e.vpnMessage,
		ConfigLocked:      e.configLockedLocked(),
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

func (e *Engine) configLockedLocked() bool {
	return e.state == StateRunning || e.state == StateStarting || e.state == StateStopping
}

func (e *Engine) rejectIfConfigLocked() error {
	e.mu.Lock()
	defer e.mu.Unlock()
	if e.configLockedLocked() {
		return fmt.Errorf("остановите шлюз перед изменением подписки")
	}
	return nil
}

func (e *Engine) Import(rawURL string) (int, int, error) {
	if err := e.rejectIfConfigLocked(); err != nil {
		return 0, 0, err
	}
	return e.importURL(rawURL)
}

func (e *Engine) Refresh() (int, int, error) {
	if err := e.rejectIfConfigLocked(); err != nil {
		return 0, 0, err
	}
	b, err := secret.ReadFile(secret.URLPath(config.SecretDir(e.home)))
	if err != nil {
		return 0, 0, fmt.Errorf("сохранённая подписка не найдена")
	}
	return e.importURL(strings.TrimSpace(string(b)))
}

func (e *Engine) DeleteSubscription() error {
	e.mu.Lock()
	defer e.mu.Unlock()
	if e.configLockedLocked() {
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
	e.mu.Lock()
	defer e.mu.Unlock()
	if e.configLockedLocked() {
		return 0, 0, fmt.Errorf("остановите шлюз перед изменением подписки")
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
	defer e.mu.Unlock()
	if e.configLockedLocked() {
		return fmt.Errorf("сменить сервер можно только после остановки шлюза")
	}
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
		return nil
	}
	if e.state == StateStopping {
		e.mu.Unlock()
		return fmt.Errorf("шлюз останавливается")
	}
	gen := e.startGen.Add(1)
	e.state = StateStarting
	e.message = "Запуск VPN-ядра и SNI-прокси..."
	e.lanIP = strings.TrimSpace(lanIP)
	if prefix > 0 && prefix <= 32 {
		e.prefix = prefix
	}
	e.vpnReady.Store(false)
	e.vpnFails = 0
	e.vpnMessage = "Проверка VPN ещё не выполнялась."
	e.mu.Unlock()

	if err := e.waitStartHold(gen); err != nil {
		return e.finishStart(gen, err)
	}
	return e.finishStart(gen, e.startLocked(gen))
}

func (e *Engine) finishStart(gen uint64, err error) error {
	e.mu.Lock()
	cancelled := e.startGen.Load() != gen || e.state == StateStopping || e.state == StateStopped
	e.mu.Unlock()
	if cancelled || err != nil {
		e.releaseResources()
	}
	e.mu.Lock()
	defer e.mu.Unlock()
	if e.startGen.Load() != gen || e.state == StateStopping || e.state == StateStopped || cancelled {
		if e.state != StateError {
			e.state = StateStopped
			if e.message == "" || e.message == "Остановка шлюза..." || e.message == "Запуск VPN-ядра и SNI-прокси..." {
				e.message = "Запуск остановлен."
			}
		}
		if err == nil {
			return errStartCancelled
		}
		return err
	}
	if err != nil {
		e.state = StateError
		e.message = userError(err)
		e.vpnReady.Store(false)
		e.vpnMessage = e.message
		return fmt.Errorf("%s", e.message)
	}
	e.state = StateRunning
	e.message = "Шлюз работает. Это не подтверждает воспроизведение YouTube."
	e.vpnReady.Store(true)
	e.vpnFails = 0
	e.vpnMessage = "Контрольное HTTPS-соединение через VPN выполнено."
	return nil
}

func (e *Engine) startLocked(gen uint64) error {
	if err := e.ensureStartActive(gen); err != nil {
		return err
	}
	e.mu.Lock()
	lanIP := e.lanIP
	prefix := e.prefix
	e.mu.Unlock()
	lan := policy.ParseIPv4(lanIP)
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
	if err := e.ensureStartActive(gen); err != nil {
		return err
	}
	inst, err := xcore.StartInstance("json", raw)
	if err != nil {
		return fmt.Errorf("vpn core start failed: %w", err)
	}
	e.mu.Lock()
	if e.startGen.Load() != gen {
		e.mu.Unlock()
		_ = inst.Close()
		return errStartCancelled
	}
	e.core = inst
	e.mu.Unlock()
	if err := waitReady(socksAddr, 8*time.Second); err != nil {
		return err
	}
	if err := e.ensureStartActive(gen); err != nil {
		return err
	}
	dialer := socks.Dialer{Proxy: socksAddr, User: user, Pass: pass}
	if err := probeHTTPS(dialer); err != nil {
		return fmt.Errorf("vpn probe failed: %w", err)
	}
	if err := e.ensureStartActive(gen); err != nil {
		return err
	}

	_, network, err := net.ParseCIDR(fmt.Sprintf("%s/%d", lan.String(), prefix))
	if err != nil {
		return fmt.Errorf("invalid wifi prefix")
	}
	sniAddr := net.JoinHostPort(lan.String(), fmt.Sprintf("%d", sniPort))
	if err := portFree(sniAddr); err != nil {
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
		return fmt.Errorf("sni start failed: %w", err)
	}
	e.mu.Lock()
	if e.startGen.Load() != gen {
		e.mu.Unlock()
		proxy.Stop()
		return errStartCancelled
	}
	e.sni = proxy
	e.socks = dialer
	e.mu.Unlock()
	return nil
}

func (e *Engine) Stop() error {
	return e.stopWithStatus(StateStopped, "Шлюз остановлен. Верните штатный DNS телевизора.", false)
}

func (e *Engine) StopWithReason(reason string) error {
	reason = strings.TrimSpace(reason)
	if reason == "" {
		reason = "Шлюз остановлен из-за изменения сети."
	}
	return e.stopWithStatus(StateError, sanitize(reason), true)
}

func (e *Engine) stopWithStatus(finalState, message string, keepError bool) error {
	e.startGen.Add(1)
	e.mu.Lock()
	if e.core == nil && e.sni == nil && (e.state == StateStopped || e.state == StateError) {
		if e.state == StateError {
			// Resource cleanup must not replace the original start/network diagnostic.
			e.mu.Unlock()
			e.ready.Store(false)
			e.vpnReady.Store(false)
			return nil
		}
		if !keepError {
			e.message = message
		}
		e.mu.Unlock()
		e.ready.Store(false)
		e.vpnReady.Store(false)
		return nil
	}
	e.state = StateStopping
	e.message = "Остановка шлюза..."
	e.mu.Unlock()

	e.releaseResources()
	e.mu.Lock()
	e.state = finalState
	e.message = message
	e.vpnReady.Store(false)
	if !keepError {
		e.vpnMessage = ""
		e.vpnFails = 0
	}
	e.mu.Unlock()
	return nil
}

func (e *Engine) releaseResources() {
	e.mu.Lock()
	defer e.mu.Unlock()
	e.releaseResourcesLocked()
}

func (e *Engine) releaseResourcesLocked() {
	sni := e.sni
	core := e.core
	e.sni = nil
	e.core = nil
	e.socks = socks.Dialer{}
	e.ready.Store(false)
	if sni != nil {
		sni.Stop()
	}
	if core != nil {
		_ = core.Close()
	}
	_ = os.RemoveAll(config.RuntimeDir(e.home))
}

func (e *Engine) ensureStartActive(gen uint64) error {
	if e.startGen.Load() != gen {
		return errStartCancelled
	}
	e.mu.Lock()
	state := e.state
	e.mu.Unlock()
	if state == StateStopping || state == StateStopped {
		return errStartCancelled
	}
	return nil
}

func (e *Engine) waitStartHold(gen uint64) error {
	hold := startHold
	if hold == nil {
		return nil
	}
	for {
		if err := e.ensureStartActive(gen); err != nil {
			return err
		}
		select {
		case <-hold:
			return nil
		case <-time.After(20 * time.Millisecond):
		}
	}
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
	running := e.state == StateRunning
	e.mu.Unlock()
	if !ready || !running {
		return fmt.Errorf("vpn core is not ready")
	}
	err := probeHTTPS(dialer)
	e.mu.Lock()
	defer e.mu.Unlock()
	if e.state != StateRunning {
		return err
	}
	if err != nil {
		e.vpnFails++
		if e.vpnFails >= 3 {
			e.vpnReady.Store(false)
			e.vpnMessage = "Удалённое VPN-соединение временно недоступно."
		} else {
			e.vpnMessage = "Кратковременная ошибка проверки VPN. Повтор будет выполнен позже."
		}
		return err
	}
	e.vpnFails = 0
	e.vpnReady.Store(true)
	e.vpnMessage = "Контрольное HTTPS-соединение через VPN выполнено."
	return nil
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
	case strings.Contains(low, "нужен физический wi-fi"):
		return "Нужен физический Wi-Fi IPv4 шлюза."
	case strings.Contains(low, "запуск отменён"):
		return "Запуск шлюза отменён."
	case strings.Contains(low, "сначала импортируйте подписку"):
		return "Сначала импортируйте подписку."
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
