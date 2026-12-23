package xraycfg

import (
	"encoding/json"
	"strings"
	"testing"
)

func TestBuildDoesNotEmbedSubscriptionNoise(t *testing.T) {
	raw, err := Build(Input{
		SOCKSPort: 18780,
		SOCKSUser: "u",
		SOCKSPass: "p",
		Outbound: map[string]any{
			"protocol": "vless",
			"settings": map[string]any{"address": "edge.example.test", "port": 443, "id": "00000000-0000-4000-8000-000000000001"},
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	var cfg map[string]any
	if err := json.Unmarshal(raw, &cfg); err != nil {
		t.Fatal(err)
	}
	if _, ok := cfg["dns"]; ok {
		t.Fatal("subscription dns must not be copied")
	}
	if _, ok := cfg["routing"]; ok {
		t.Fatal("subscription routing must not be copied")
	}
	inbounds := cfg["inbounds"].([]any)
	in := inbounds[0].(map[string]any)
	if in["listen"] != "127.0.0.1" {
		t.Fatal("socks must be loopback")
	}
	if !strings.Contains(string(raw), `"auth": "password"`) {
		t.Fatal("socks auth required")
	}
	if !strings.Contains(string(raw), `"loglevel": "warning"`) {
		t.Fatal("runtime log must stay at warning")
	}
}
