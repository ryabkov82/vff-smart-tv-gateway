package cli

import (
	"bufio"
	"fmt"
	"io"
	"os"
	"os/signal"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"time"

	"github.com/vpnforfriends/vff-smart-tv-gateway/internal/app"
	"github.com/vpnforfriends/vff-smart-tv-gateway/internal/config"
	"github.com/vpnforfriends/vff-smart-tv-gateway/internal/core"
	"github.com/vpnforfriends/vff-smart-tv-gateway/internal/lifecycle"
	"github.com/vpnforfriends/vff-smart-tv-gateway/internal/secret"
)

const Version = app.Version

func Run(args []string, stdin io.Reader, stdout, stderr io.Writer) int {
	if len(args) == 0 {
		fmt.Fprint(stdout, helpText)
		return 0
	}
	home, err := config.HomeDir()
	if err != nil {
		fmt.Fprintln(stderr, err)
		return 1
	}
	if args[0] != "help" && args[0] != "-h" && args[0] != "--help" && args[0] != "version" {
		if err := config.PrepareHome(home); err != nil {
			fmt.Fprintln(stderr, err)
			return 1
		}
	}
	switch args[0] {
	case "help", "-h", "--help":
		fmt.Fprint(stdout, helpText)
		return 0
	case "version":
		fmt.Fprintf(stdout, "vff-smart-tv-gateway %s\n", Version)
		return 0
	case "setup":
		return cmdSetup(home, args[1:], stdin, stdout, stderr)
	case "import":
		return cmdImport(home, stdin, stdout, stderr)
	case "servers":
		return cmdServers(home, stdout, stderr)
	case "select":
		return cmdSelect(home, args[1:], stdout, stderr)
	case "run":
		return cmdRun(home, stdout, stderr)
	case "diagnose":
		return cmdDiagnose(home, stdout, stderr)
	default:
		fmt.Fprintf(stderr, "unknown command %q\n", args[0])
		return 2
	}
}

func cmdSetup(home string, args []string, stdin io.Reader, stdout, stderr io.Writer) int {
	svc := app.New(home)
	cfg := config.Default()
	if existing, err := config.Load(home); err == nil {
		cfg = existing
	}
	flags := parseFlags(args)
	in := bufio.NewReader(stdin)
	cfg.LANIP = firstNonEmpty(flags["lan-ip"], cfg.LANIP, app.DetectLAN())
	if flags["tv-ip"] != "" {
		cfg.TVIPs = app.SplitCSV(flags["tv-ip"])
	}
	cfg.UpstreamDNS = firstNonEmpty(flags["upstream-dns"], cfg.UpstreamDNS, app.SuggestUpstreamDNS(cfg.LANIP), "192.168.0.1")
	if flags["dns-port"] != "" {
		cfg.DNSPort = atoiDefault(flags["dns-port"], cfg.DNSPort)
	}
	if flags["sni-port"] != "" {
		cfg.SNIPort = atoiDefault(flags["sni-port"], cfg.SNIPort)
	}
	if flags["socks-port"] != "" {
		cfg.SOCKSPort = atoiDefault(flags["socks-port"], cfg.SOCKSPort)
	}
	if flags["yes"] == "" {
		cfg.LANIP = prompt(in, stdout, "LAN IPv4 шлюза", cfg.LANIP)
		cfg.TVIPs = app.SplitCSV(prompt(in, stdout, "IP телевизоров через запятую", strings.Join(cfg.TVIPs, ",")))
		cfg.UpstreamDNS = prompt(in, stdout, "Штатный DNS", cfg.UpstreamDNS)
	}
	domains := cfg.Domains
	if flags["domains"] != "" {
		domains = app.SplitCSV(flags["domains"])
	}
	if err := svc.SaveSetup(app.SetupInput{
		LANIP:       cfg.LANIP,
		TVIPs:       cfg.TVIPs,
		UpstreamDNS: cfg.UpstreamDNS,
		DNSPort:     cfg.DNSPort,
		SNIPort:     cfg.SNIPort,
		SOCKSPort:   cfg.SOCKSPort,
		Domains:     domains,
	}); err != nil {
		fmt.Fprintln(stderr, err)
		return 1
	}
	fmt.Fprintf(stdout, "Настройка сохранена в %s\n", home)
	fmt.Fprintln(stdout, "Дальше: gateway import, затем gateway servers / select / run")
	return 0
}

func cmdImport(home string, stdin io.Reader, stdout, stderr io.Writer) int {
	fmt.Fprint(stdout, "Вставьте HTTPS URL подписки и нажмите Enter:\n")
	line, err := bufio.NewReader(stdin).ReadString('\n')
	if err != nil && len(strings.TrimSpace(line)) == 0 {
		fmt.Fprintln(stderr, "пустой ввод")
		return 1
	}
	res, err := app.New(home).Import(strings.TrimSpace(line))
	if err != nil {
		fmt.Fprintln(stderr, err)
		return 1
	}
	fmt.Fprintf(stdout, "Импортировано профилей: %d, поддерживаемых: %d\n", res.Profiles, res.Supported)
	return 0
}

func cmdServers(home string, stdout, stderr io.Writer) int {
	profiles, err := app.LoadProfiles(home)
	if err != nil {
		fmt.Fprintln(stderr, err)
		return 1
	}
	for _, p := range profiles {
		state := "skip"
		if p.Supported {
			state = p.Transport
		}
		fmt.Fprintf(stdout, "[%d] %s  %s\n", p.Index, p.Name, state)
	}
	return 0
}

func cmdSelect(home string, args []string, stdout, stderr io.Writer) int {
	if len(args) != 1 {
		fmt.Fprintln(stderr, "usage: gateway select <index>")
		return 2
	}
	idx, err := strconv.Atoi(args[0])
	if err != nil {
		fmt.Fprintln(stderr, "index must be a number")
		return 2
	}
	profiles, err := app.LoadProfiles(home)
	if err != nil {
		fmt.Fprintln(stderr, err)
		return 1
	}
	if err := app.New(home).Select(idx); err != nil {
		fmt.Fprintln(stderr, err)
		return 1
	}
	fmt.Fprintf(stdout, "Выбран профиль [%d] %s (%s)\n", idx, profiles[idx].Name, profiles[idx].Transport)
	return 0
}

func cmdRun(home string, stdout, stderr io.Writer) int {
	cfg, err := config.Load(home)
	if err != nil {
		fmt.Fprintln(stderr, err)
		return 1
	}
	rt, err := lifecycle.Start(home, cfg)
	if err != nil {
		fmt.Fprintln(stderr, err)
		return 1
	}
	defer rt.Stop()
	fmt.Fprintf(stdout, "Gateway запущен: DNS %s:%d, SNI %s:%d, профиль %s\n", cfg.LANIP, cfg.DNSPort, cfg.LANIP, cfg.SNIPort, rt.Profile().Name)
	fmt.Fprintln(stdout, "Остановка: Ctrl+C. После остановки верните штатный DNS телевизора.")
	ch := make(chan os.Signal, 1)
	signal.Notify(ch, os.Interrupt, syscall.SIGTERM)
	ticker := time.NewTicker(2 * time.Second)
	defer ticker.Stop()
	for {
		select {
		case <-ch:
			fmt.Fprintln(stdout, "Остановка...")
			return 0
		case <-ticker.C:
			if err := rt.Healthy(); err != nil {
				fmt.Fprintln(stderr, "шлюз больше не доступен:", err)
				fmt.Fprintln(stdout, "Остановка...")
				return 1
			}
		}
	}
}

func cmdDiagnose(home string, stdout, stderr io.Writer) int {
	cfg, err := config.Load(home)
	if err != nil {
		fmt.Fprintln(stderr, "config:", err)
		return 1
	}
	fmt.Fprintf(stdout, "lan=%s dns_port=%d sni_port=%d upstream=%s\n", cfg.LANIP, cfg.DNSPort, cfg.SNIPort, cfg.UpstreamDNS)
	bin, err := core.FindBinary(config.CoreDir(home))
	if err != nil {
		fmt.Fprintln(stderr, "core:", err)
		return 1
	}
	fmt.Fprintf(stdout, "core=%s hash=ok\n", filepath.Base(bin))
	if _, err := secret.ReadFile(secret.CachePath(config.SecretDir(home))); err != nil {
		fmt.Fprintln(stderr, "subscription cache missing")
		return 1
	}
	fmt.Fprintln(stdout, "subscription cache present")
	rt, err := lifecycle.StartTransport(home, cfg)
	if err != nil {
		fmt.Fprintln(stderr, "start:", err)
		return 1
	}
	defer rt.Stop()
	if err := rt.ProbeHTTPS(); err != nil {
		fmt.Fprintln(stderr, "transport probe failed")
		return 1
	}
	fmt.Fprintln(stdout, "transport probe ok")
	return 0
}

func parseFlags(args []string) map[string]string {
	out := map[string]string{}
	for i := 0; i < len(args); i++ {
		a := args[i]
		if !strings.HasPrefix(a, "--") {
			continue
		}
		key := strings.TrimPrefix(a, "--")
		if key == "yes" {
			out[key] = "1"
			continue
		}
		if i+1 < len(args) {
			out[key] = args[i+1]
			i++
		}
	}
	return out
}

func prompt(in *bufio.Reader, stdout io.Writer, label, def string) string {
	if def != "" {
		fmt.Fprintf(stdout, "%s [%s]: ", label, def)
	} else {
		fmt.Fprintf(stdout, "%s: ", label)
	}
	line, _ := in.ReadString('\n')
	line = strings.TrimSpace(line)
	if line == "" {
		return def
	}
	return line
}

func firstNonEmpty(v ...string) string {
	for _, s := range v {
		if strings.TrimSpace(s) != "" {
			return s
		}
	}
	return ""
}

func atoiDefault(s string, def int) int {
	n, err := strconv.Atoi(s)
	if err != nil {
		return def
	}
	return n
}

const helpText = `VFF Smart TV Gateway

Команды:
  gateway setup       первичная настройка
  gateway import      импорт HTTPS-подписки из stdin
  gateway servers     список профилей
  gateway select N    выбор поддерживаемого профиля
  gateway run         запуск в foreground
  gateway diagnose    проверка ядра и транспорта
  gateway version
`
