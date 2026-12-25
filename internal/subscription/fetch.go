package subscription

import (
	"fmt"
	"io"
	"net/http"
	"net/url"
	"runtime"
	"strings"
	"time"

	"github.com/vpnforfriends/vff-smart-tv-gateway/internal/tlsroots"
)

const (
	maxBody     = 2 << 20
	maxRedirect = 3
	userAgent   = "Happ/3.0.0"
)

type FetchResult struct {
	Body    []byte
	Headers http.Header
}

func Fetch(rawURL, hwid string) (FetchResult, error) {
	u, err := url.Parse(strings.TrimSpace(rawURL))
	if err != nil || u.Scheme != "https" || u.Host == "" {
		return FetchResult{}, fmt.Errorf("subscription url must be https")
	}
	tlsCfg, err := tlsroots.Config(u.Hostname())
	if err != nil {
		return FetchResult{}, err
	}
	client := &http.Client{
		Timeout: 25 * time.Second,
		Transport: &http.Transport{
			TLSClientConfig: tlsCfg,
			Proxy:           http.ProxyFromEnvironment,
		},
		CheckRedirect: func(req *http.Request, via []*http.Request) error {
			if len(via) >= maxRedirect {
				return fmt.Errorf("too many redirects")
			}
			if req.URL.Scheme != "https" {
				return fmt.Errorf("redirect to non-https rejected")
			}
			return nil
		},
	}
	req, err := http.NewRequest(http.MethodGet, u.String(), nil)
	if err != nil {
		return FetchResult{}, err
	}
	req.Header.Set("User-Agent", userAgent)
	req.Header.Set("Accept", "*/*")
	req.Header.Set("x-hwid", hwid)
	req.Header.Set("x-device-os", deviceOS())
	req.Header.Set("x-ver-os", runtime.GOARCH)
	req.Header.Set("x-device-model", "VFFSmartTVGateway")
	resp, err := client.Do(req)
	if err != nil {
		return FetchResult{}, fmt.Errorf("subscription fetch failed: %v", sanitizeNetErr(err))
	}
	defer resp.Body.Close()
	if resp.StatusCode == http.StatusNotFound {
		return FetchResult{}, fmt.Errorf("subscription http 404; HWID may be required or device limit reached")
	}
	if resp.StatusCode != http.StatusOK {
		return FetchResult{}, fmt.Errorf("subscription http %d", resp.StatusCode)
	}
	limited := io.LimitReader(resp.Body, maxBody+1)
	body, err := io.ReadAll(limited)
	if err != nil {
		return FetchResult{}, fmt.Errorf("subscription read failed")
	}
	if len(body) > maxBody {
		return FetchResult{}, fmt.Errorf("subscription body too large")
	}
	if strings.EqualFold(resp.Header.Get("x-hwid-max-devices-reached"), "true") {
		return FetchResult{}, fmt.Errorf("subscription device limit reached")
	}
	return FetchResult{Body: body, Headers: resp.Header.Clone()}, nil
}

func sanitizeNetErr(err error) string {
	msg := err.Error()
	for {
		i := strings.Index(msg, "https://")
		if i < 0 {
			return msg
		}
		rest := msg[i+8:]
		end := len(rest)
		for j, r := range rest {
			if r == '"' || r == ' ' || r == '\n' {
				end = j
				break
			}
		}
		msg = msg[:i] + "<url>" + rest[end:]
	}
}

func deviceOS() string {
	switch runtime.GOOS {
	case "windows":
		return "Windows"
	case "darwin":
		return "macOS"
	case "android":
		return "Android"
	default:
		return runtime.GOOS
	}
}
