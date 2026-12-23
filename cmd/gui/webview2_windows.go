//go:build windows

package main

import (
	"strings"

	"golang.org/x/sys/windows/registry"
)

const webView2Client = `{F3017226-FE2A-4295-8BDF-00C3A9A7E4C5}`

func getWebView2Version() (string, error) {
	paths := []struct {
		root registry.Key
		path string
	}{
		{registry.LOCAL_MACHINE, `SOFTWARE\WOW6432Node\Microsoft\EdgeUpdate\Clients\` + webView2Client},
		{registry.LOCAL_MACHINE, `SOFTWARE\Microsoft\EdgeUpdate\Clients\` + webView2Client},
		{registry.CURRENT_USER, `SOFTWARE\Microsoft\EdgeUpdate\Clients\` + webView2Client},
	}
	for _, p := range paths {
		k, err := registry.OpenKey(p.root, p.path, registry.QUERY_VALUE)
		if err != nil {
			continue
		}
		ver, _, err := k.GetStringValue("pv")
		k.Close()
		if err == nil && strings.TrimSpace(ver) != "" && ver != "0.0.0.0" {
			return ver, nil
		}
	}
	return "", registry.ErrNotExist
}
