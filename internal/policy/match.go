package policy

import (
	"net"
	"strings"
)

// Normalize lowercases a DNS/SNI name and strips a trailing dot.
func Normalize(name string) string {
	name = strings.TrimSpace(name)
	name = strings.TrimSuffix(name, ".")
	return strings.ToLower(name)
}

// Matcher implements label-boundary exact and suffix matching.
type Matcher struct {
	exact  map[string]struct{}
	suffix []string
}

func New(domains []string) *Matcher {
	m := &Matcher{exact: make(map[string]struct{})}
	for _, d := range domains {
		n := Normalize(d)
		if n == "" {
			continue
		}
		m.exact[n] = struct{}{}
		m.suffix = append(m.suffix, n)
	}
	return m
}

func (m *Matcher) Allowed(name string) bool {
	if m == nil {
		return false
	}
	n := Normalize(name)
	if n == "" || net.ParseIP(n) != nil {
		return false
	}
	if _, ok := m.exact[n]; ok {
		return true
	}
	for _, s := range m.suffix {
		if strings.HasSuffix(n, "."+s) {
			return true
		}
	}
	return false
}

func (m *Matcher) Domains() []string {
	out := make([]string, 0, len(m.suffix))
	out = append(out, m.suffix...)
	return out
}

// AllowIP reports whether src is in the explicit TV allowlist.
func AllowIP(allow []net.IP, src net.IP) bool {
	if src == nil {
		return false
	}
	src = src.To16()
	for _, a := range allow {
		if a != nil && a.To16().Equal(src) {
			return true
		}
	}
	return false
}

// AllowSource reports whether src is in the explicit IP list or in one of the
// permitted local networks. Empty lists reject every source.
func AllowSource(allow []net.IP, nets []*net.IPNet, src net.IP) bool {
	if AllowIP(allow, src) {
		return true
	}
	if src == nil {
		return false
	}
	for _, n := range nets {
		if n != nil && n.Contains(src) {
			return true
		}
	}
	return false
}

func ParseIPv4(s string) net.IP {
	ip := net.ParseIP(strings.TrimSpace(s))
	if ip == nil {
		return nil
	}
	return ip.To4()
}
