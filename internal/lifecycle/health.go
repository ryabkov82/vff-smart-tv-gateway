package lifecycle

import (
	"fmt"
	"net"
	"strconv"
	"time"

	"github.com/miekg/dns"
)

func LocalIPv4Present(ip string) bool {
	want := net.ParseIP(ip)
	if want == nil {
		return false
	}
	want = want.To4()
	if want == nil {
		return false
	}
	if want.IsLoopback() {
		return true
	}
	ifaces, err := net.Interfaces()
	if err != nil {
		return false
	}
	for _, iface := range ifaces {
		if iface.Flags&net.FlagUp == 0 {
			continue
		}
		addrs, _ := iface.Addrs()
		for _, a := range addrs {
			var got net.IP
			switch v := a.(type) {
			case *net.IPNet:
				got = v.IP.To4()
			case *net.IPAddr:
				got = v.IP.To4()
			}
			if got != nil && got.Equal(want) {
				return true
			}
		}
	}
	return false
}

func tcpAlive(ip string, port int) error {
	addr := net.JoinHostPort(ip, fmt.Sprintf("%d", port))
	conn, err := net.DialTimeout("tcp", addr, 400*time.Millisecond)
	if err != nil {
		return err
	}
	return conn.Close()
}

func udpDNSAlive(ip string, port int) error {
	client := &dns.Client{Net: "udp", Timeout: 400 * time.Millisecond}
	msg := new(dns.Msg)
	msg.SetQuestion("health-check.invalid.", dns.TypeA)
	_, _, err := client.Exchange(msg, net.JoinHostPort(ip, strconv.Itoa(port)))
	return err
}

func (r *Runtime) Healthy() error {
	if r == nil || !r.Ready() {
		return fmt.Errorf("vpn core is not ready")
	}
	if !LocalIPv4Present(r.cfg.LANIP) {
		return fmt.Errorf("lan interface unavailable")
	}
	if err := tcpAlive(r.cfg.LANIP, r.cfg.DNSPort); err != nil {
		return fmt.Errorf("dns listener unavailable")
	}
	if err := udpDNSAlive(r.cfg.LANIP, r.cfg.DNSPort); err != nil {
		return fmt.Errorf("dns listener unavailable")
	}
	if err := tcpAlive(r.cfg.LANIP, r.cfg.SNIPort); err != nil {
		return fmt.Errorf("sni listener unavailable")
	}
	return nil
}
