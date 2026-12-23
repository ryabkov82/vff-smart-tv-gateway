package subscription

import (
	"encoding/base64"
	"encoding/json"
	"fmt"
	"net/url"
	"strconv"
	"strings"
)

func parseMaybeURIList(body []byte) ([]Profile, bool, error) {
	text := strings.TrimSpace(string(body))
	if text == "" {
		return nil, false, nil
	}
	raw := text
	if !strings.Contains(text, "://") {
		decoded, err := base64.StdEncoding.DecodeString(strings.ReplaceAll(text, "\n", ""))
		if err != nil {
			decoded, err = base64.RawStdEncoding.DecodeString(strings.ReplaceAll(text, "\n", ""))
		}
		if err != nil {
			return nil, false, nil
		}
		raw = string(decoded)
	}
	if !strings.Contains(raw, "://") {
		return nil, false, nil
	}
	var profiles []Profile
	idx := 0
	for _, line := range strings.Split(raw, "\n") {
		line = strings.TrimSpace(line)
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		p, err := profileFromURI(idx, line)
		if err != nil {
			profiles = append(profiles, Profile{Index: idx, Name: fmt.Sprintf("profile-%d", idx+1), Reason: "unsupported uri"})
			idx++
			continue
		}
		profiles = append(profiles, p)
		idx++
	}
	if len(profiles) == 0 {
		return nil, false, nil
	}
	return profiles, true, nil
}

func profileFromURI(idx int, raw string) (Profile, error) {
	u, err := url.Parse(raw)
	if err != nil {
		return Profile{}, err
	}
	name := u.Fragment
	if name == "" {
		name = fmt.Sprintf("profile-%d", idx+1)
	}
	q := u.Query()
	switch strings.ToLower(u.Scheme) {
	case "vless":
		if q.Get("type") != "xhttp" && q.Get("type") != "splithttp" {
			return Profile{Index: idx, Name: name, Transport: "vless/" + q.Get("type"), Reason: "unsupported transport"}, nil
		}
		if q.Get("security") != "tls" {
			return Profile{Index: idx, Name: name, Reason: "only tls transport security is accepted"}, nil
		}
		port := 443
		if u.Port() != "" {
			port, _ = strconv.Atoi(u.Port())
		}
		ob := map[string]any{
			"protocol": "vless",
			"settings": map[string]any{
				"address":    u.Hostname(),
				"port":       port,
				"id":         u.User.Username(),
				"encryption": first(q.Get("encryption"), "none"),
				"flow":       q.Get("flow"),
			},
			"streamSettings": map[string]any{
				"network":  "xhttp",
				"security": "tls",
				"tlsSettings": map[string]any{
					"serverName":  first(q.Get("sni"), u.Hostname()),
					"fingerprint": q.Get("fp"),
				},
				"xhttpSettings": xhttpFromURI(q),
			},
		}
		norm, transport, err := NormalizeOutbound(ob)
		if err != nil {
			return Profile{Index: idx, Name: name, Reason: err.Error()}, nil
		}
		return Profile{Index: idx, Name: name, Transport: transport, Supported: true, Outbound: norm}, nil
	case "hysteria2", "hy2":
		port := 443
		if u.Port() != "" {
			port, _ = strconv.Atoi(u.Port())
		}
		ob := map[string]any{
			"protocol": "hysteria",
			"settings": map[string]any{"address": u.Hostname(), "port": port, "version": 2},
			"streamSettings": map[string]any{
				"network":  "hysteria",
				"security": "tls",
				"hysteriaSettings": map[string]any{
					"version": 2,
					"auth":    u.User.Username(),
				},
				"tlsSettings": map[string]any{
					"serverName":  first(q.Get("sni"), u.Hostname()),
					"fingerprint": q.Get("fp"),
					"alpn":        []any{"h3"},
				},
			},
		}
		norm, transport, err := NormalizeOutbound(ob)
		if err != nil {
			return Profile{Index: idx, Name: name, Reason: err.Error()}, nil
		}
		return Profile{Index: idx, Name: name, Transport: transport, Supported: true, Outbound: norm}, nil
	default:
		return Profile{}, fmt.Errorf("unsupported scheme")
	}
}

func first(v, def string) string {
	if strings.TrimSpace(v) == "" {
		return def
	}
	return v
}

func xhttpFromURI(q url.Values) map[string]any {
	out := map[string]any{
		"path": q.Get("path"),
		"host": q.Get("host"),
		"mode": first(q.Get("mode"), "auto"),
	}
	if raw := strings.TrimSpace(q.Get("extra")); raw != "" {
		var extra map[string]any
		if err := json.Unmarshal([]byte(raw), &extra); err == nil {
			out["extra"] = extra
		}
	}
	return out
}
