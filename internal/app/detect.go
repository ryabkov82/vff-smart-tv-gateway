package app

import (
	"net"
	"strings"
)

func ListLANInterfaces() []Iface {
	ifaces, _ := net.Interfaces()
	var out []Iface
	seen := map[string]struct{}{}
	for _, iface := range ifaces {
		if iface.Flags&net.FlagUp == 0 || iface.Flags&net.FlagLoopback != 0 {
			continue
		}
		addrs, _ := iface.Addrs()
		for _, a := range addrs {
			ip := addrIPv4(a)
			if ip == nil || !isLANIPv4(ip) {
				continue
			}
			s := ip.String()
			if _, ok := seen[s]; ok {
				continue
			}
			seen[s] = struct{}{}
			out = append(out, Iface{Name: iface.Name, IP: s})
		}
	}
	return out
}

func PreferredLAN(ifaces []Iface) string {
	for _, iface := range ifaces {
		ip := net.ParseIP(iface.IP).To4()
		if ip != nil && ip[0] == 192 && ip[1] == 168 {
			return iface.IP
		}
	}
	if len(ifaces) > 0 {
		return ifaces[0].IP
	}
	return ""
}

func DetectLAN() string {
	return PreferredLAN(ListLANInterfaces())
}

func SuggestUpstreamDNS(lanIP string) string {
	if dns := platformUpstreamDNS(lanIP); dns != "" && dns != lanIP {
		return dns
	}
	ip := net.ParseIP(strings.TrimSpace(lanIP)).To4()
	if ip == nil {
		return ""
	}
	return net.IPv4(ip[0], ip[1], ip[2], 1).String()
}

func addrIPv4(a net.Addr) net.IP {
	switch v := a.(type) {
	case *net.IPNet:
		return v.IP.To4()
	case *net.IPAddr:
		return v.IP.To4()
	default:
		return nil
	}
}

func isLANIPv4(ip net.IP) bool {
	if ip == nil || ip.IsLoopback() || ip.IsLinkLocalUnicast() || ip.IsMulticast() {
		return false
	}
	return ip.IsPrivate()
}
