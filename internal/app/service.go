package app

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/vpnforfriends/vff-smart-tv-gateway/internal/config"
	"github.com/vpnforfriends/vff-smart-tv-gateway/internal/core"
	"github.com/vpnforfriends/vff-smart-tv-gateway/internal/lifecycle"
	"github.com/vpnforfriends/vff-smart-tv-gateway/internal/secret"
	"github.com/vpnforfriends/vff-smart-tv-gateway/internal/subscription"
)

const Version = "0.1.0-beta.2"

const (
	StateStopped  = "stopped"
	StateStarting = "starting"
	StateRunning  = "running"
	StateStopping = "stopping"
	StateError    = "error"
)

const (
	SubMissing     = "missing"
	SubImported    = "imported"
	SubUpdateError = "update_error"
)

type Service struct {
	home string

	mu           sync.Mutex
	state        string
	message      string
	updateFailed bool
	rt           *lifecycle.Runtime
	watch        chan struct{}
}

type Snapshot struct {
	State             string   `json:"state"`
	Message           string   `json:"message"`
	NeedsSetup        bool     `json:"needs_setup"`
	HasSubscription   bool     `json:"has_subscription"`
	SubscriptionState string   `json:"subscription_state"`
	LANIP             string   `json:"lan_ip"`
	TVIPs             []string `json:"tv_ips"`
	UpstreamDNS       string   `json:"upstream_dns"`
	DNSAddress        string   `json:"dns_address"`
	DNSPort           int      `json:"dns_port"`
	SelectedIndex     int      `json:"selected_index"`
	SelectedName      string   `json:"selected_name"`
	SelectedTransport string   `json:"selected_transport"`
	CanChangeServer   bool     `json:"can_change_server"`
	RestoreDNSWarning string   `json:"restore_dns_warning"`
}

type Server struct {
	Index     int    `json:"index"`
	Name      string `json:"name"`
	Transport string `json:"transport"`
	Supported bool   `json:"supported"`
}

type SetupInput struct {
	LANIP       string   `json:"lan_ip"`
	TVIPs       []string `json:"tv_ips"`
	UpstreamDNS string   `json:"upstream_dns"`
	DNSPort     int      `json:"dns_port,omitempty"`
	SNIPort     int      `json:"sni_port,omitempty"`
	SOCKSPort   int      `json:"socks_port,omitempty"`
	Domains     []string `json:"domains,omitempty"`
}

type ImportResult struct {
	Profiles  int `json:"profiles"`
	Supported int `json:"supported"`
}

type Iface struct {
	Name string `json:"name"`
	IP   string `json:"ip"`
}

type DetectResult struct {
	Interfaces   []Iface `json:"interfaces"`
	SuggestedLAN string  `json:"suggested_lan"`
	SuggestedDNS string  `json:"suggested_dns"`
}

func New(home string) *Service {
	return &Service{home: home, state: StateStopped}
}

func Open() (*Service, error) {
	home, err := config.HomeDir()
	if err != nil {
		return nil, err
	}
	if err := config.PrepareHome(home); err != nil {
		return nil, err
	}
	return New(home), nil
}

func (s *Service) Home() string { return s.home }

func (s *Service) Detect() DetectResult {
	ifaces := ListLANInterfaces()
	lan := PreferredLAN(ifaces)
	return DetectResult{
		Interfaces:   ifaces,
		SuggestedLAN: lan,
		SuggestedDNS: SuggestUpstreamDNS(lan),
	}
}

func (s *Service) Snapshot() Snapshot {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.snapshotLocked()
}

func (s *Service) snapshotLocked() Snapshot {
	out := Snapshot{
		State:             s.state,
		Message:           s.message,
		SelectedIndex:     -1,
		CanChangeServer:   s.state == StateStopped || s.state == StateError,
		RestoreDNSWarning: "После остановки шлюза верните штатный DNS телевизора.",
	}
	cfg, err := config.Load(s.home)
	if err != nil {
		out.NeedsSetup = true
		if det := s.Detect(); out.LANIP == "" {
			out.LANIP = det.SuggestedLAN
			out.UpstreamDNS = det.SuggestedDNS
			out.DNSAddress = det.SuggestedLAN
		}
	} else {
		out.LANIP = cfg.LANIP
		out.TVIPs = append([]string(nil), cfg.TVIPs...)
		out.UpstreamDNS = cfg.UpstreamDNS
		out.DNSAddress = cfg.LANIP
		out.DNSPort = cfg.DNSPort
		out.SelectedIndex = cfg.ProfileIndex
		out.SelectedName = cfg.ProfileName
		if profiles, err := LoadProfiles(s.home); err == nil {
			if p, err := selectedProfile(profiles, cfg); err == nil {
				out.SelectedIndex = p.Index
				out.SelectedName = p.Name
				out.SelectedTransport = p.Transport
			}
		}
	}
	if _, err := secret.ReadFile(secret.CachePath(config.SecretDir(s.home))); err == nil {
		out.HasSubscription = true
		if s.updateFailed {
			out.SubscriptionState = SubUpdateError
		} else {
			out.SubscriptionState = SubImported
		}
	} else {
		out.NeedsSetup = true
		out.SubscriptionState = SubMissing
	}
	if out.NeedsSetup && out.Message == "" && s.state == StateStopped {
		out.Message = "Завершите первоначальную настройку."
	}
	return out
}

func (s *Service) SaveSetup(in SetupInput) error {
	s.mu.Lock()
	running := s.state == StateRunning || s.state == StateStarting || s.state == StateStopping
	s.mu.Unlock()
	if running {
		return fmt.Errorf("остановите шлюз перед изменением настроек")
	}
	cfg := config.Default()
	if existing, err := config.Load(s.home); err == nil {
		cfg = existing
	}
	cfg.LANIP = strings.TrimSpace(in.LANIP)
	cfg.TVIPs = cleanIPs(in.TVIPs)
	cfg.UpstreamDNS = strings.TrimSpace(in.UpstreamDNS)
	if in.DNSPort > 0 {
		cfg.DNSPort = in.DNSPort
	}
	if in.SNIPort > 0 {
		cfg.SNIPort = in.SNIPort
	}
	if in.SOCKSPort > 0 {
		cfg.SOCKSPort = in.SOCKSPort
	}
	if len(in.Domains) > 0 {
		cfg.Domains = in.Domains
	}
	if len(cfg.Domains) == 0 {
		domains, err := LoadYouTubeProfile()
		if err != nil {
			return err
		}
		cfg.Domains = domains
	}
	if err := config.Save(s.home, cfg); err != nil {
		return fmt.Errorf("%s", UserError(err))
	}
	if _, err := secret.LoadOrCreateHWID(config.SecretDir(s.home)); err != nil {
		return fmt.Errorf("не удалось сохранить идентификатор устройства")
	}
	if _, err := core.Ensure(config.CoreDir(s.home)); err != nil {
		return fmt.Errorf("ядро Xray: %s", UserError(err))
	}
	s.mu.Lock()
	if s.state == StateError {
		s.state = StateStopped
		s.message = ""
	}
	s.mu.Unlock()
	return nil
}

func (s *Service) Import(rawURL string) (ImportResult, error) {
	return s.importURL(rawURL)
}

func (s *Service) Refresh() (ImportResult, error) {
	b, err := secret.ReadFile(secret.URLPath(config.SecretDir(s.home)))
	if err != nil {
		s.markUpdateFailed()
		return ImportResult{}, fmt.Errorf("сохранённая подписка не найдена")
	}
	rawURL := strings.TrimSpace(string(b))
	if rawURL == "" {
		s.markUpdateFailed()
		return ImportResult{}, fmt.Errorf("сохранённая подписка не найдена")
	}
	return s.importURL(rawURL)
}

func (s *Service) importURL(rawURL string) (ImportResult, error) {
	rawURL = strings.TrimSpace(rawURL)
	if rawURL == "" {
		return ImportResult{}, fmt.Errorf("вставьте HTTPS URL подписки")
	}
	hwid, err := secret.LoadOrCreateHWID(config.SecretDir(s.home))
	if err != nil {
		return ImportResult{}, fmt.Errorf("не удалось сохранить идентификатор устройства")
	}
	res, err := subscription.Fetch(rawURL, hwid)
	if err != nil {
		s.markUpdateFailed()
		return ImportResult{}, fmt.Errorf("%s", UserError(err))
	}
	profiles, err := subscription.Parse(res.Body)
	if err != nil {
		s.markUpdateFailed()
		return ImportResult{}, fmt.Errorf("%s", UserError(err))
	}
	if err := secret.WriteFile(secret.CachePath(config.SecretDir(s.home)), res.Body); err != nil {
		s.markUpdateFailed()
		return ImportResult{}, fmt.Errorf("не удалось сохранить кэш профилей")
	}
	if err := secret.WriteFile(secret.URLPath(config.SecretDir(s.home)), []byte(rawURL+"\n")); err != nil {
		s.markUpdateFailed()
		return ImportResult{}, fmt.Errorf("не удалось сохранить подписку")
	}
	s.clearUpdateFailed()
	return ImportResult{Profiles: len(profiles), Supported: len(subscription.Supported(profiles))}, nil
}

func (s *Service) markUpdateFailed() {
	if _, err := secret.ReadFile(secret.CachePath(config.SecretDir(s.home))); err != nil {
		return
	}
	s.mu.Lock()
	s.updateFailed = true
	s.mu.Unlock()
}

func (s *Service) clearUpdateFailed() {
	s.mu.Lock()
	s.updateFailed = false
	s.mu.Unlock()
}

func (s *Service) Servers() ([]Server, error) {
	profiles, err := LoadProfiles(s.home)
	if err != nil {
		return nil, err
	}
	out := make([]Server, 0, len(profiles))
	for _, p := range profiles {
		if !p.Supported {
			continue
		}
		out = append(out, Server{Index: p.Index, Name: p.Name, Transport: p.Transport, Supported: true})
	}
	return out, nil
}

func (s *Service) Select(index int) error {
	s.mu.Lock()
	if s.state == StateRunning || s.state == StateStarting || s.state == StateStopping {
		s.mu.Unlock()
		return fmt.Errorf("сменить сервер можно только после остановки шлюза")
	}
	s.mu.Unlock()
	profiles, err := LoadProfiles(s.home)
	if err != nil {
		return err
	}
	if index < 0 || index >= len(profiles) || !profiles[index].Supported {
		return fmt.Errorf("профиль недоступен")
	}
	cfg, err := config.Load(s.home)
	if err != nil {
		return fmt.Errorf("сначала сохраните настройки шлюза")
	}
	cfg.ProfileIndex = index
	cfg.ProfileName = profiles[index].Name
	if err := config.Save(s.home, cfg); err != nil {
		return err
	}
	return nil
}

func (s *Service) Start() error {
	s.mu.Lock()
	if s.state == StateRunning || s.state == StateStarting {
		s.mu.Unlock()
		return fmt.Errorf("шлюз уже запускается или работает")
	}
	s.state = StateStarting
	s.message = "Запуск DNS, SNI-прокси и VPN-ядра..."
	s.mu.Unlock()

	cfg, err := config.Load(s.home)
	if err != nil {
		return s.failStart(fmt.Errorf("сначала сохраните настройки шлюза"))
	}
	if _, err := core.Ensure(config.CoreDir(s.home)); err != nil {
		return s.failStart(fmt.Errorf("ядро Xray: %w", err))
	}
	rt, err := lifecycle.Start(s.home, cfg)
	if err != nil {
		return s.failStart(err)
	}
	if !rt.Ready() {
		rt.Stop()
		return s.failStart(fmt.Errorf("шлюз не готов"))
	}

	s.mu.Lock()
	s.rt = rt
	s.state = StateRunning
	s.message = "Шлюз работает. DNS телевизора: " + cfg.LANIP
	s.watch = make(chan struct{})
	watch := s.watch
	s.mu.Unlock()
	go s.watchRuntime(rt, watch)
	return nil
}

func (s *Service) failStart(err error) error {
	s.mu.Lock()
	s.rt = nil
	s.state = StateError
	s.message = UserError(err)
	s.mu.Unlock()
	return fmt.Errorf("%s", UserError(err))
}

func (s *Service) watchRuntime(rt *lifecycle.Runtime, stop <-chan struct{}) {
	ticker := time.NewTicker(2 * time.Second)
	defer ticker.Stop()
	for {
		select {
		case <-stop:
			return
		case <-ticker.C:
			err := rt.Healthy()
			if err == nil {
				continue
			}
			s.mu.Lock()
			if s.rt != rt || s.state != StateRunning {
				s.mu.Unlock()
				return
			}
			s.state = StateError
			if rt.Ready() {
				s.message = "LAN-интерфейс или слушатели шлюза недоступны. Шлюз остановлен."
			} else {
				s.message = "VPN-ядро неожиданно завершилось. Выбранные домены больше не обслуживаются."
			}
			s.rt = nil
			s.mu.Unlock()
			rt.Stop()
			return
		}
	}
}

func (s *Service) Stop() error {
	s.mu.Lock()
	if s.state == StateStopped && s.rt == nil {
		s.message = "Шлюз остановлен. Верните штатный DNS телевизора."
		s.mu.Unlock()
		return nil
	}
	s.state = StateStopping
	s.message = "Остановка шлюза..."
	rt := s.rt
	watch := s.watch
	s.rt = nil
	s.watch = nil
	s.mu.Unlock()
	if watch != nil {
		close(watch)
	}
	if rt != nil {
		rt.Stop()
	}
	s.mu.Lock()
	s.state = StateStopped
	s.message = "Шлюз остановлен. Верните штатный DNS телевизора."
	s.mu.Unlock()
	return nil
}

func (s *Service) Shutdown() {
	_ = s.Stop()
}

func LoadProfiles(home string) ([]subscription.Profile, error) {
	b, err := secret.ReadFile(secret.CachePath(config.SecretDir(home)))
	if err != nil {
		return nil, fmt.Errorf("сначала импортируйте подписку")
	}
	return subscription.Parse(b)
}

func LoadYouTubeProfile() ([]string, error) {
	candidates := []string{filepath.Join("profiles", "youtube.json")}
	if exe, err := os.Executable(); err == nil {
		candidates = append(candidates, filepath.Join(filepath.Dir(exe), "profiles", "youtube.json"))
	}
	for _, c := range candidates {
		b, err := os.ReadFile(c)
		if err != nil {
			continue
		}
		var p struct {
			Domains []string `json:"domains"`
		}
		if err := json.Unmarshal(b, &p); err != nil {
			return nil, err
		}
		if len(p.Domains) > 0 {
			return p.Domains, nil
		}
	}
	return []string{"youtube.com", "youtu.be", "googlevideo.com", "ytimg.com", "ggpht.com", "youtubei.googleapis.com"}, nil
}

func selectedProfile(profiles []subscription.Profile, cfg config.Config) (subscription.Profile, error) {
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

func cleanIPs(in []string) []string {
	var out []string
	seen := map[string]struct{}{}
	for _, raw := range in {
		for _, p := range strings.Split(raw, ",") {
			p = strings.TrimSpace(p)
			if p == "" {
				continue
			}
			if _, ok := seen[p]; ok {
				continue
			}
			seen[p] = struct{}{}
			out = append(out, p)
		}
	}
	return out
}

func SplitCSV(s string) []string { return cleanIPs([]string{s}) }
