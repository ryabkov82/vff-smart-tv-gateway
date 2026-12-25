package extdns

import (
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"net"
	"os"
	"os/signal"
	"path/filepath"
	"strings"
	"syscall"
	"time"

	"github.com/vpnforfriends/vff-smart-tv-gateway/internal/dnsserver"
	"github.com/vpnforfriends/vff-smart-tv-gateway/internal/policy"
)

const Version = "0.1.0-alpha.1"

type Options struct {
	ListenIP  string
	Port      int
	AllowIP   string
	GatewayIP string
	Upstream  string
	Domains   []string
	TTL       uint32
	Timeout   time.Duration
}

func Run(args []string, stdout, stderr io.Writer) error {
	opts, err := Parse(args)
	if err != nil {
		fmt.Fprint(stderr, helpText)
		return err
	}
	return Serve(opts, stdout)
}

func Parse(args []string) (Options, error) {
	fs := flag.NewFlagSet("extdns", flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	listen := fs.String("listen", "0.0.0.0", "IPv4 address to bind")
	port := fs.Int("port", 53, "UDP/TCP DNS port")
	allow := fs.String("allow-ip", "", "public IPv4 of the test home network")
	gateway := fs.String("gateway-ip", "", "LAN IPv4 of the Android gateway")
	upstream := fs.String("upstream", "1.1.1.1", "upstream resolver for other names")
	domainsFile := fs.String("domains", "", "path to youtube.json; default searches profiles/youtube.json")
	ttl := fs.Uint("ttl", 30, "TTL for synthetic answers")
	timeout := fs.Duration("timeout", 0, "optional automatic stop after this duration")
	if err := fs.Parse(args); err != nil {
		return Options{}, err
	}
	opts := Options{
		ListenIP:  strings.TrimSpace(*listen),
		Port:      *port,
		AllowIP:   strings.TrimSpace(*allow),
		GatewayIP: strings.TrimSpace(*gateway),
		Upstream:  strings.TrimSpace(*upstream),
		TTL:       uint32(*ttl),
		Timeout:   *timeout,
	}
	domains, err := loadDomains(*domainsFile)
	if err != nil {
		return Options{}, err
	}
	opts.Domains = domains
	return opts, Validate(opts)
}

func Validate(opts Options) error {
	if policy.ParseIPv4(opts.ListenIP) == nil && opts.ListenIP != "0.0.0.0" {
		return fmt.Errorf("listen must be an IPv4 address")
	}
	if opts.Port <= 0 || opts.Port > 65535 {
		return fmt.Errorf("port must be between 1 and 65535")
	}
	if policy.ParseIPv4(opts.AllowIP) == nil {
		return fmt.Errorf("allow-ip must be the public IPv4 of the test network")
	}
	if ip := policy.ParseIPv4(opts.GatewayIP); ip == nil || (!ip.IsPrivate() && !ip.IsLoopback()) {
		return fmt.Errorf("gateway-ip must be the LAN IPv4 of the Android gateway")
	}
	if policy.ParseIPv4(opts.Upstream) == nil {
		return fmt.Errorf("upstream must be an IPv4 address")
	}
	if opts.Upstream == opts.ListenIP || opts.Upstream == opts.GatewayIP {
		return fmt.Errorf("upstream must not point to the experimental DNS or the gateway")
	}
	if len(opts.Domains) == 0 {
		return fmt.Errorf("domain list is empty")
	}
	return nil
}

func Serve(opts Options, stdout io.Writer) error {
	listen := policy.ParseIPv4(opts.ListenIP)
	if opts.ListenIP == "0.0.0.0" {
		listen = net.IPv4zero
	}
	server := &dnsserver.Server{
		ListenIP:    listen,
		Port:        opts.Port,
		GatewayIP:   policy.ParseIPv4(opts.GatewayIP),
		Upstream:    opts.Upstream,
		Allow:       []net.IP{policy.ParseIPv4(opts.AllowIP)},
		Matcher:     policy.New(opts.Domains),
		VPNReady:    func() bool { return true },
		TTL:         opts.TTL,
		MaxInflight: 64,
	}
	if err := server.Start(); err != nil {
		return fmt.Errorf("experimental dns start failed: %w", err)
	}
	defer server.Stop()

	fmt.Fprintf(stdout, "experimental DNS %s\n", Version)
	fmt.Fprintf(stdout, "listen %s:%d\n", opts.ListenIP, opts.Port)
	fmt.Fprintf(stdout, "allow-ip %s\n", opts.AllowIP)
	fmt.Fprintf(stdout, "gateway-ip %s\n", opts.GatewayIP)
	fmt.Fprintf(stdout, "domains %d\n", len(opts.Domains))
	fmt.Fprintln(stdout, "this is a temporary acceptance tool, not a public resolver")
	fmt.Fprintln(stdout, "stop with Ctrl+C")

	sig := make(chan os.Signal, 1)
	signal.Notify(sig, os.Interrupt, syscall.SIGTERM)
	defer signal.Stop(sig)
	if opts.Timeout > 0 {
		timer := time.NewTimer(opts.Timeout)
		defer timer.Stop()
		select {
		case <-sig:
		case <-timer.C:
			fmt.Fprintln(stdout, "stopped by timeout")
		}
	} else {
		<-sig
	}
	fmt.Fprintln(stdout, "experimental DNS stopped")
	return nil
}

func loadDomains(path string) ([]string, error) {
	candidates := []string{}
	if strings.TrimSpace(path) != "" {
		candidates = append(candidates, path)
	}
	candidates = append(candidates, filepath.Join("profiles", "youtube.json"))
	if exe, err := os.Executable(); err == nil {
		candidates = append(candidates, filepath.Join(filepath.Dir(exe), "profiles", "youtube.json"))
	}
	for _, candidate := range candidates {
		b, err := os.ReadFile(candidate)
		if err != nil {
			continue
		}
		var profile struct {
			Domains []string `json:"domains"`
		}
		if err := json.Unmarshal(b, &profile); err != nil {
			return nil, err
		}
		if len(profile.Domains) > 0 {
			return profile.Domains, nil
		}
	}
	return nil, fmt.Errorf("youtube domain profile not found")
}

const helpText = `Temporary experimental DNS for Android Gateway acceptance.

  extdns --allow-ip PUBLIC_IPV4 --gateway-ip ANDROID_LAN_IPV4 [--listen 0.0.0.0] [--port 53] [--upstream 1.1.1.1] [--timeout 2h]

The server answers only the allowed public IP. Target domains receive the
Android LAN address; AAAA/HTTPS/SVCB receive NODATA. Other queries go upstream.
This is not a Production Cloud DNS service.
`
