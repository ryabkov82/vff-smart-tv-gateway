package xraycfg

import (
	"encoding/json"
	"fmt"
)

type Input struct {
	SOCKSPort int
	SOCKSUser string
	SOCKSPass string
	Outbound  map[string]any
}

func Build(in Input) ([]byte, error) {
	if in.SOCKSPort <= 0 || in.SOCKSUser == "" || in.SOCKSPass == "" {
		return nil, fmt.Errorf("socks credentials required")
	}
	if in.Outbound == nil {
		return nil, fmt.Errorf("outbound required")
	}
	cfg := map[string]any{
		"log": map[string]any{"loglevel": "warning"},
		"inbounds": []any{
			map[string]any{
				"listen":   "127.0.0.1",
				"port":     in.SOCKSPort,
				"protocol": "socks",
				"settings": map[string]any{
					"udp":  false,
					"auth": "password",
					"accounts": []any{
						map[string]any{"user": in.SOCKSUser, "pass": in.SOCKSPass},
					},
				},
			},
		},
		"outbounds": []any{in.Outbound},
	}
	return json.MarshalIndent(cfg, "", "  ")
}
