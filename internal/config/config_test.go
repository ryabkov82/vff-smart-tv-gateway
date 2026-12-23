package config

import (
	"os"
	"testing"
)

func TestValidateRejectsPublicLANIP(t *testing.T) {
	cfg := Default()
	cfg.LANIP = "203.0.113.10"
	cfg.TVIPs = []string{"192.168.0.20"}
	cfg.UpstreamDNS = "192.168.0.1"
	cfg.Domains = []string{"youtube.com"}
	if err := cfg.Validate(); err == nil {
		t.Fatal("public lan_ip must be rejected")
	}
}

func TestValidateAllowsPrivateAndLoopback(t *testing.T) {
	for _, lan := range []string{"192.168.0.51", "127.0.0.1"} {
		cfg := Default()
		cfg.LANIP = lan
		cfg.TVIPs = []string{"127.0.0.1"}
		cfg.UpstreamDNS = "1.1.1.1"
		cfg.Domains = []string{"youtube.com"}
		if err := cfg.Validate(); err != nil {
			t.Fatalf("%s: %v", lan, err)
		}
	}
}

func TestSaveReplacesExistingConfig(t *testing.T) {
	home := t.TempDir()
	cfg := Default()
	cfg.LANIP = "192.168.0.51"
	cfg.TVIPs = []string{"192.168.0.20"}
	cfg.UpstreamDNS = "192.168.0.1"
	cfg.Domains = []string{"youtube.com"}
	if err := Save(home, cfg); err != nil {
		t.Fatal(err)
	}
	cfg.TVIPs = []string{"192.168.0.21"}
	if err := Save(home, cfg); err != nil {
		t.Fatal(err)
	}
	got, err := Load(home)
	if err != nil {
		t.Fatal(err)
	}
	if len(got.TVIPs) != 1 || got.TVIPs[0] != "192.168.0.21" {
		t.Fatalf("saved config was not replaced: %+v", got.TVIPs)
	}
	if _, err := os.Stat(Path(home) + ".tmp"); !os.IsNotExist(err) {
		t.Fatal("temporary config must be removed")
	}
}
