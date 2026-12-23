//go:build windows

package app

import (
	"net"
	"unsafe"

	"golang.org/x/sys/windows"
)

func platformUpstreamDNS(lanIP string) string {
	want := net.ParseIP(lanIP).To4()
	if want == nil {
		return ""
	}
	var size uint32
	flags := uint32(windows.GAA_FLAG_INCLUDE_GATEWAYS)
	_ = windows.GetAdaptersAddresses(windows.AF_UNSPEC, flags, 0, nil, &size)
	if size == 0 {
		return ""
	}
	buf := make([]byte, size)
	addr := (*windows.IpAdapterAddresses)(unsafe.Pointer(&buf[0]))
	if err := windows.GetAdaptersAddresses(windows.AF_UNSPEC, flags, 0, addr, &size); err != nil {
		return ""
	}
	var fallbackDNS, fallbackGW string
	for addr != nil {
		matched := adapterHasIPv4(addr, want)
		dns := firstIPv4DNS(addr)
		gw := firstIPv4Gateway(addr)
		if matched {
			if dns != "" {
				return dns
			}
			if gw != "" {
				return gw
			}
		}
		if fallbackDNS == "" {
			fallbackDNS = dns
		}
		if fallbackGW == "" {
			fallbackGW = gw
		}
		addr = addr.Next
	}
	if fallbackDNS != "" {
		return fallbackDNS
	}
	return fallbackGW
}

func adapterHasIPv4(addr *windows.IpAdapterAddresses, want net.IP) bool {
	for ua := addr.FirstUnicastAddress; ua != nil; ua = ua.Next {
		ip := ua.Address.IP().To4()
		if ip != nil && ip.Equal(want) {
			return true
		}
	}
	return false
}

func firstIPv4DNS(addr *windows.IpAdapterAddresses) string {
	for dns := addr.FirstDnsServerAddress; dns != nil; dns = dns.Next {
		if ip := dns.Address.IP().To4(); ip != nil {
			return ip.String()
		}
	}
	return ""
}

func firstIPv4Gateway(addr *windows.IpAdapterAddresses) string {
	for gw := addr.FirstGatewayAddress; gw != nil; gw = gw.Next {
		if ip := gw.Address.IP().To4(); ip != nil {
			return ip.String()
		}
	}
	return ""
}
