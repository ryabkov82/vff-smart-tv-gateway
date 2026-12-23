package subscription

import (
	"encoding/json"
	"fmt"
	"strings"
)

type Profile struct {
	Index     int
	Name      string
	Transport string
	Supported bool
	Reason    string
	Outbound  map[string]any
}

type rawConfig struct {
	Remarks   string           `json:"remarks"`
	Outbounds []map[string]any `json:"outbounds"`
}

func Parse(body []byte) ([]Profile, error) {
	body = bytesTrim(body)
	if len(body) == 0 {
		return nil, fmt.Errorf("empty subscription")
	}
	if body[0] != '[' && body[0] != '{' {
		if profiles, ok, err := parseMaybeURIList(body); ok || err != nil {
			return profiles, err
		}
	}
	var items []rawConfig
	if body[0] == '[' {
		if err := json.Unmarshal(body, &items); err != nil {
			return nil, fmt.Errorf("subscription json array is invalid")
		}
	} else if body[0] == '{' {
		var one rawConfig
		if err := json.Unmarshal(body, &one); err != nil {
			return nil, fmt.Errorf("subscription json object is invalid")
		}
		items = []rawConfig{one}
	} else {
		return nil, fmt.Errorf("subscription is not xray json")
	}
	if len(items) == 1 && strings.Contains(strings.ToLower(items[0].Remarks), "not supported") {
		return nil, fmt.Errorf("subscription endpoint rejected this client; HWID or user-agent contract failed")
	}
	out := make([]Profile, 0, len(items))
	for i, item := range items {
		p := Profile{Index: i, Name: strings.TrimSpace(item.Remarks)}
		if p.Name == "" {
			p.Name = fmt.Sprintf("profile-%d", i+1)
		}
		ob := firstProxy(item.Outbounds)
		if ob == nil {
			p.Reason = "no proxy outbound"
			out = append(out, p)
			continue
		}
		norm, transport, err := NormalizeOutbound(ob)
		if err != nil {
			p.Reason = err.Error()
			p.Transport = transport
			out = append(out, p)
			continue
		}
		p.Supported = true
		p.Transport = transport
		p.Outbound = norm
		out = append(out, p)
	}
	return out, nil
}

func firstProxy(obs []map[string]any) map[string]any {
	for _, ob := range obs {
		proto, _ := ob["protocol"].(string)
		switch strings.ToLower(proto) {
		case "freedom", "blackhole", "dns", "loopback":
			continue
		default:
			return ob
		}
	}
	return nil
}

func bytesTrim(b []byte) []byte {
	return []byte(strings.TrimSpace(string(b)))
}

func Supported(profiles []Profile) []Profile {
	var out []Profile
	for _, p := range profiles {
		if p.Supported {
			out = append(out, p)
		}
	}
	return out
}
