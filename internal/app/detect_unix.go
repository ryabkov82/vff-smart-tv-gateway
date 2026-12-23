//go:build !windows

package app

func platformUpstreamDNS(lanIP string) string {
	_ = lanIP
	return ""
}
