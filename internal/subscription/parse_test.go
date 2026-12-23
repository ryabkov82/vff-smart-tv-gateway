package subscription

import (
	"os"
	"path/filepath"
	"runtime"
	"testing"
)

func TestParseSyntheticSubscription(t *testing.T) {
	_, file, _, _ := runtime.Caller(0)
	body, err := os.ReadFile(filepath.Join(filepath.Dir(file), "..", "..", "testdata", "subscription", "vff-xray.json"))
	if err != nil {
		t.Fatal(err)
	}
	profiles, err := Parse(body)
	if err != nil {
		t.Fatal(err)
	}
	if len(profiles) != 4 {
		t.Fatalf("got %d profiles", len(profiles))
	}
	if !profiles[0].Supported || profiles[0].Transport != "vless-xhttp" {
		t.Fatalf("xhttp profile: %+v", profiles[0])
	}
	settings := profiles[0].Outbound["settings"].(map[string]any)
	if _, ok := settings["vnext"]; ok {
		t.Fatal("vnext must be flattened")
	}
	if settings["address"] != "edge.example.test" {
		t.Fatalf("address=%v", settings["address"])
	}
	if !profiles[1].Supported || profiles[1].Transport != "hysteria2" {
		t.Fatalf("hy2 profile: %+v", profiles[1])
	}
	if profiles[2].Supported {
		t.Fatal("reality must stay unsupported in MVP")
	}
}

func TestRejectAllowInsecure(t *testing.T) {
	ob := map[string]any{
		"protocol": "vless",
		"settings": map[string]any{
			"address": "edge.example.test",
			"port":    443,
			"id":      "00000000-0000-4000-8000-000000000001",
		},
		"streamSettings": map[string]any{
			"network":  "xhttp",
			"security": "tls",
			"tlsSettings": map[string]any{
				"serverName":    "edge.example.test",
				"allowInsecure": true,
			},
		},
	}
	if _, _, err := NormalizeOutbound(ob); err == nil {
		t.Fatal("expected allowInsecure rejection")
	}
}

func TestJSONWithURLIsNotTreatedAsURIList(t *testing.T) {
	body := []byte(`[{"remarks":"Demo","outbounds":[{"protocol":"vless","settings":{"address":"edge.example.test","port":443,"id":"00000000-0000-4000-8000-000000000001"},"streamSettings":{"network":"xhttp","security":"tls","tlsSettings":{"serverName":"edge.example.test"},"xhttpSettings":{"path":"https://example.test/x"}}}]}]`)
	profiles, err := Parse(body)
	if err != nil {
		t.Fatal(err)
	}
	if len(profiles) != 1 || !profiles[0].Supported {
		t.Fatalf("%+v", profiles)
	}
}

func TestParseURIList(t *testing.T) {
	_, file, _, _ := runtime.Caller(0)
	body, err := os.ReadFile(filepath.Join(filepath.Dir(file), "..", "..", "testdata", "subscription", "uri-list.txt"))
	if err != nil {
		t.Fatal(err)
	}
	profiles, err := Parse(body)
	if err != nil {
		t.Fatal(err)
	}
	if len(profiles) != 3 || !profiles[0].Supported || profiles[0].Transport != "vless-xhttp" {
		t.Fatalf("%+v", profiles)
	}
	if !profiles[1].Supported || profiles[1].Transport != "hysteria2" {
		t.Fatalf("hy2 uri: %+v", profiles[1])
	}
	if profiles[2].Supported {
		t.Fatal("reality uri must stay unsupported")
	}
}

func TestStubRejected(t *testing.T) {
	_, err := Parse([]byte(`[{"remarks":"App not supported","outbounds":[{"protocol":"freedom"}]}]`))
	if err == nil {
		t.Fatal("expected stub rejection")
	}
}

func TestPreserveXHTTPExtra(t *testing.T) {
	ob := map[string]any{
		"protocol": "vless",
		"settings": map[string]any{
			"address":    "edge.example.test",
			"port":       443,
			"id":         "00000000-0000-4000-8000-000000000001",
			"encryption": "none",
		},
		"streamSettings": map[string]any{
			"network":  "xhttp",
			"security": "tls",
			"tlsSettings": map[string]any{
				"serverName":  "edge.example.test",
				"fingerprint": "firefox",
			},
			"xhttpSettings": map[string]any{
				"path": "/sync",
				"host": "edge.example.test",
				"mode": "packet-up",
				"extra": map[string]any{
					"uplinkHTTPMethod":    "GET",
					"uplinkDataPlacement": "header",
					"scMaxEachPostBytes":  16384,
					"unknownDangerous":    "drop-me",
				},
			},
		},
	}
	norm, transport, err := NormalizeOutbound(ob)
	if err != nil {
		t.Fatal(err)
	}
	if transport != "vless-xhttp" {
		t.Fatalf("transport=%s", transport)
	}
	stream := norm["streamSettings"].(map[string]any)
	xhttp := stream["xhttpSettings"].(map[string]any)
	extra := xhttp["extra"].(map[string]any)
	if extra["uplinkHTTPMethod"] != "GET" || extra["uplinkDataPlacement"] != "header" {
		t.Fatalf("extra not preserved: %#v", extra)
	}
	if _, ok := extra["unknownDangerous"]; ok {
		t.Fatal("unexpected extra key copied")
	}
}
