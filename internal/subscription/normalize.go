package subscription

import (
	"fmt"
	"strings"
)

func NormalizeOutbound(ob map[string]any) (map[string]any, string, error) {
	proto := strings.ToLower(asString(ob["protocol"]))
	stream, _ := ob["streamSettings"].(map[string]any)
	network := strings.ToLower(asString(stream["network"]))
	security := strings.ToLower(asString(stream["security"]))
	if security != "tls" {
		return nil, proto, fmt.Errorf("only tls transport security is accepted")
	}
	tlsSettings, _ := stream["tlsSettings"].(map[string]any)
	if tlsSettings == nil {
		return nil, proto, fmt.Errorf("tls settings missing")
	}
	if asBool(tlsSettings["allowInsecure"]) {
		return nil, proto, fmt.Errorf("allowInsecure is rejected")
	}
	tlsOut := map[string]any{}
	copyIf(tlsOut, tlsSettings, "serverName", "fingerprint", "alpn", "enableSessionResumption")
	if asString(tlsOut["serverName"]) == "" {
		return nil, proto, fmt.Errorf("tls serverName is required")
	}

	switch {
	case proto == "vless" && (network == "xhttp" || network == "splithttp"):
		flat, err := flattenVLESS(ob["settings"])
		if err != nil {
			return nil, "vless-xhttp", err
		}
		xhttp, _ := stream["xhttpSettings"].(map[string]any)
		if xhttp == nil {
			xhttp, _ = stream["splithttpSettings"].(map[string]any)
		}
		xout := map[string]any{}
		copyIf(xout, xhttp, "path", "host", "mode", "headers")
		if extra := copyAllowedMap(xhttp["extra"], xhttpExtraKeys); extra != nil {
			xout["extra"] = extra
		}
		return map[string]any{
			"tag":      "proxy",
			"protocol": "vless",
			"settings": flat,
			"streamSettings": map[string]any{
				"network":       "xhttp",
				"security":      "tls",
				"tlsSettings":   tlsOut,
				"xhttpSettings": xout,
			},
		}, "vless-xhttp", nil
	case proto == "hysteria" || network == "hysteria":
		settings, _ := ob["settings"].(map[string]any)
		hy, _ := stream["hysteriaSettings"].(map[string]any)
		if settings == nil || hy == nil {
			return nil, "hysteria2", fmt.Errorf("hysteria settings missing")
		}
		if asInt(settings["version"]) != 2 && asInt(hy["version"]) != 2 {
			return nil, "hysteria2", fmt.Errorf("only hysteria2 is supported")
		}
		auth := asString(hy["auth"])
		if auth == "" {
			return nil, "hysteria2", fmt.Errorf("hysteria auth missing")
		}
		addr := asString(settings["address"])
		port := asInt(settings["port"])
		if addr == "" || port <= 0 {
			return nil, "hysteria2", fmt.Errorf("hysteria address/port missing")
		}
		hyOut := map[string]any{
			"version": 2,
			"auth":    auth,
		}
		copyIf(hyOut, hy, "up", "down", "udphop")
		return map[string]any{
			"tag":      "proxy",
			"protocol": "hysteria",
			"settings": map[string]any{
				"address": addr,
				"port":    port,
				"version": 2,
			},
			"streamSettings": map[string]any{
				"network":          "hysteria",
				"security":         "tls",
				"hysteriaSettings": hyOut,
				"tlsSettings":      tlsOut,
			},
		}, "hysteria2", nil
	default:
		return nil, proto + "/" + network, fmt.Errorf("unsupported transport")
	}
}

func flattenVLESS(settings any) (map[string]any, error) {
	m, _ := settings.(map[string]any)
	if m == nil {
		return nil, fmt.Errorf("vless settings missing")
	}
	if addr := asString(m["address"]); addr != "" {
		id := asString(m["id"])
		port := asInt(m["port"])
		if id == "" || port <= 0 {
			return nil, fmt.Errorf("flat vless settings incomplete")
		}
		enc := asString(m["encryption"])
		if enc == "" {
			enc = "none"
		}
		return map[string]any{
			"address":    addr,
			"port":       port,
			"id":         id,
			"encryption": enc,
			"flow":       asString(m["flow"]),
		}, nil
	}
	vnext, _ := m["vnext"].([]any)
	if len(vnext) == 0 {
		return nil, fmt.Errorf("vless endpoint missing")
	}
	node, _ := vnext[0].(map[string]any)
	users, _ := node["users"].([]any)
	if node == nil || len(users) == 0 {
		return nil, fmt.Errorf("vless user missing")
	}
	user, _ := users[0].(map[string]any)
	addr := asString(node["address"])
	port := asInt(node["port"])
	id := asString(user["id"])
	if addr == "" || port <= 0 || id == "" {
		return nil, fmt.Errorf("vnext fields incomplete")
	}
	enc := asString(user["encryption"])
	if enc == "" {
		enc = "none"
	}
	return map[string]any{
		"address":    addr,
		"port":       port,
		"id":         id,
		"encryption": enc,
		"flow":       asString(user["flow"]),
	}, nil
}

func copyIf(dst, src map[string]any, keys ...string) {
	if src == nil {
		return
	}
	for _, k := range keys {
		if v, ok := src[k]; ok && v != nil {
			dst[k] = v
		}
	}
}

var xhttpExtraKeys = map[string]struct{}{
	"headers":              {},
	"noGRPCHeader":         {},
	"noSSEHeader":          {},
	"scMaxBufferedPosts":   {},
	"scMaxEachPostBytes":   {},
	"scMinPostsIntervalMs": {},
	"seqKey":               {},
	"seqPlacement":         {},
	"serverMaxHeaderBytes": {},
	"sessionIDKey":         {},
	"sessionIDLength":      {},
	"sessionIDPlacement":   {},
	"sessionKey":           {},
	"sessionPlacement":     {},
	"uplinkChunkSize":      {},
	"uplinkDataPlacement":  {},
	"uplinkHTTPMethod":     {},
	"xPaddingBytes":        {},
	"xPaddingHeader":       {},
	"xPaddingKey":          {},
	"xPaddingMethod":       {},
	"xPaddingObfsMode":     {},
	"xPaddingPlacement":    {},
	"xmux":                 {},
}

func copyAllowedMap(src any, allow map[string]struct{}) map[string]any {
	m, _ := src.(map[string]any)
	if m == nil {
		return nil
	}
	out := map[string]any{}
	for k, v := range m {
		if _, ok := allow[k]; !ok || v == nil {
			continue
		}
		out[k] = v
	}
	if len(out) == 0 {
		return nil
	}
	return out
}

func asString(v any) string {
	s, _ := v.(string)
	return s
}

func asBool(v any) bool {
	b, _ := v.(bool)
	return b
}

func asInt(v any) int {
	switch n := v.(type) {
	case float64:
		return int(n)
	case int:
		return n
	case int64:
		return int(n)
	case jsonNumber:
		i, _ := n.Int64()
		return int(i)
	default:
		return 0
	}
}

type jsonNumber interface {
	Int64() (int64, error)
}
