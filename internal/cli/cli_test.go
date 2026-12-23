package cli

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestSetupImportSelectWithoutSecretsInArgs(t *testing.T) {
	home := t.TempDir()
	t.Setenv("VFF_GATEWAY_HOME", home)
	if err := os.MkdirAll(filepath.Join(home, "core"), 0o700); err != nil {
		t.Fatal(err)
	}
	if src := testXray(); src != "" {
		if b, err := os.ReadFile(src); err == nil {
			name := "xray"
			if filepath.Ext(src) == ".exe" {
				name = "xray.exe"
			}
			if err := os.WriteFile(filepath.Join(home, "core", name), b, 0o700); err != nil {
				t.Fatal(err)
			}
		}
	}
	var out, errb bytes.Buffer
	code := Run([]string{"setup", "--yes", "--lan-ip", "192.168.0.51", "--tv-ip", "192.168.0.20", "--upstream-dns", "192.168.0.1", "--dns-port", "15353", "--sni-port", "18443", "--socks-port", "18780"}, strings.NewReader(""), &out, &errb)
	if code != 0 {
		t.Fatalf("setup failed: %s %s", out.String(), errb.String())
	}
	fixture, err := os.ReadFile(filepath.Join("..", "..", "testdata", "subscription", "vff-xray.json"))
	if err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(home, "secrets"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(home, "secrets", "subscription.json"), fixture, 0o600); err != nil {
		t.Fatal(err)
	}
	out.Reset()
	if code := Run([]string{"servers"}, strings.NewReader(""), &out, &errb); code != 0 {
		t.Fatalf("servers: %s", errb.String())
	}
	if !strings.Contains(out.String(), "vless-xhttp") || !strings.Contains(out.String(), "hysteria2") {
		t.Fatalf("servers output: %s", out.String())
	}
	if code := Run([]string{"select", "0"}, strings.NewReader(""), &out, &errb); code != 0 {
		t.Fatalf("select: %s", errb.String())
	}
}

func testXray() string {
	candidates := []string{
		os.Getenv("VFF_TEST_XRAY"),
		os.Getenv("VFF_XRAY_BIN"),
		"/tmp/vff-mvp-tools/xray/linux/xray",
		"/tmp/vff-mvp-tools/xray/win/xray.exe",
		"/tmp/vff-mvp-tools/xray/windows/xray.exe",
	}
	for _, c := range candidates {
		if c == "" {
			continue
		}
		if st, err := os.Stat(c); err == nil && !st.IsDir() {
			return c
		}
	}
	return ""
}
