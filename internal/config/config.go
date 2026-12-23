package config

import (
	"encoding/json"
	"fmt"
	"net"
	"os"
	"path/filepath"
	"runtime"
	"strings"

	"github.com/vpnforfriends/vff-smart-tv-gateway/internal/policy"
	"github.com/vpnforfriends/vff-smart-tv-gateway/internal/secret"
)

const (
	DefaultDNSPort   = 53
	DefaultSNIPort   = 443
	DefaultSOCKSPort = 18780
	AppDirName       = "VFFSmartTVGateway"
)

type Config struct {
	LANIP        string   `json:"lan_ip"`
	TVIPs        []string `json:"tv_ips"`
	Domains      []string `json:"domains"`
	UpstreamDNS  string   `json:"upstream_dns"`
	DNSPort      int      `json:"dns_port"`
	SNIPort      int      `json:"sni_port"`
	SOCKSPort    int      `json:"socks_port"`
	ProfileName  string   `json:"profile_name"`
	ProfileIndex int      `json:"profile_index"`
}

func Default() Config {
	return Config{
		DNSPort:      DefaultDNSPort,
		SNIPort:      DefaultSNIPort,
		SOCKSPort:    DefaultSOCKSPort,
		ProfileIndex: -1,
	}
}

func HomeDir() (string, error) {
	if v := strings.TrimSpace(os.Getenv("VFF_GATEWAY_HOME")); v != "" {
		return v, nil
	}
	if runtime.GOOS == "windows" {
		base := os.Getenv("LOCALAPPDATA")
		if base == "" {
			return "", fmt.Errorf("LOCALAPPDATA is not set")
		}
		return filepath.Join(base, AppDirName), nil
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(home, ".config", "vff-smart-tv-gateway"), nil
}

func Path(home string) string { return filepath.Join(home, "config.json") }

func Load(home string) (Config, error) {
	cfg := Default()
	b, err := os.ReadFile(Path(home))
	if err != nil {
		return cfg, err
	}
	if err := json.Unmarshal(b, &cfg); err != nil {
		return cfg, err
	}
	cfg.applyDefaults()
	return cfg, cfg.Validate()
}

func Save(home string, cfg Config) error {
	cfg.applyDefaults()
	if err := cfg.Validate(); err != nil {
		return err
	}
	if err := os.MkdirAll(home, 0o700); err != nil {
		return err
	}
	if err := secret.Restrict(home); err != nil {
		return err
	}
	b, err := json.MarshalIndent(cfg, "", "  ")
	if err != nil {
		return err
	}
	tmp := Path(home) + ".tmp"
	if err := os.WriteFile(tmp, b, 0o600); err != nil {
		return err
	}
	if err := secret.Restrict(tmp); err != nil {
		_ = os.Remove(tmp)
		return err
	}
	if err := secret.ReplaceFile(tmp, Path(home)); err != nil {
		return err
	}
	return secret.Restrict(Path(home))
}

func PrepareHome(home string) error {
	if err := os.MkdirAll(home, 0o700); err != nil {
		return err
	}
	if err := secret.Restrict(home); err != nil {
		return err
	}
	secretDir := SecretDir(home)
	if st, err := os.Stat(secretDir); err == nil && st.IsDir() {
		if err := secret.Restrict(secretDir); err != nil {
			return err
		}
		entries, err := os.ReadDir(secretDir)
		if err != nil {
			return err
		}
		for _, e := range entries {
			if err := secret.Restrict(filepath.Join(secretDir, e.Name())); err != nil {
				return err
			}
		}
	}
	if _, err := os.Stat(Path(home)); err == nil {
		if err := secret.Restrict(Path(home)); err != nil {
			return err
		}
	}
	runtimeDir := RuntimeDir(home)
	if st, err := os.Stat(runtimeDir); err == nil && st.IsDir() {
		if err := secret.Restrict(runtimeDir); err != nil {
			return err
		}
	}
	return nil
}

func (c *Config) applyDefaults() {
	if c.DNSPort == 0 {
		c.DNSPort = DefaultDNSPort
	}
	if c.SNIPort == 0 {
		c.SNIPort = DefaultSNIPort
	}
	if c.SOCKSPort == 0 {
		c.SOCKSPort = DefaultSOCKSPort
	}
}

func (c Config) Validate() error {
	lan := policy.ParseIPv4(c.LANIP)
	if lan == nil || (!lan.IsPrivate() && !lan.IsLoopback()) {
		return fmt.Errorf("lan_ip must be a LAN IPv4 address")
	}
	if len(c.TVIPs) == 0 {
		return fmt.Errorf("at least one tv_ips entry is required")
	}
	for _, ip := range c.TVIPs {
		if policy.ParseIPv4(ip) == nil {
			return fmt.Errorf("invalid tv ip")
		}
	}
	if policy.ParseIPv4(c.UpstreamDNS) == nil {
		return fmt.Errorf("upstream_dns must be an IPv4 address")
	}
	if c.UpstreamDNS == c.LANIP {
		return fmt.Errorf("upstream_dns must not point to the gateway itself")
	}
	if len(c.Domains) == 0 {
		return fmt.Errorf("domain list is empty")
	}
	if c.DNSPort <= 0 || c.SNIPort <= 0 || c.SOCKSPort <= 0 {
		return fmt.Errorf("ports must be positive")
	}
	return nil
}

func (c Config) AllowIPs() []net.IP {
	out := make([]net.IP, 0, len(c.TVIPs)+1)
	for _, s := range c.TVIPs {
		if ip := policy.ParseIPv4(s); ip != nil {
			out = append(out, ip)
		}
	}
	return out
}

func SecretDir(home string) string  { return filepath.Join(home, "secrets") }
func RuntimeDir(home string) string { return filepath.Join(home, "runtime") }
func CoreDir(home string) string    { return filepath.Join(home, "core") }
