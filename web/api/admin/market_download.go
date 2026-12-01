package admin

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"time"

	"github.com/komari-monitor/komari/internal/config"
	"github.com/komari-monitor/komari/utils/outbound"
	"gorm.io/gorm"
)

// marketDownloadMaxBytes limits the response size of a market download.
const marketDownloadMaxBytes = 100 << 20

const marketDownloadTimeout = 45 * time.Second

// protectedMarketDownloadTransport resolves a hostname once per connection,
// checks every result, and dials the validated IP directly. Proxies are
// disabled so the destination checked here is the destination actually used.
var protectedMarketDownloadTransport = outbound.NewSSRFProtectedTransport()

// IsSSRFProtectionEnabled reports whether SSRF protection is enabled for
// market downloads. An unreadable setting is treated as enabled so callers
// using this status helper fail closed.
func IsSSRFProtectionEnabled() bool {
	enabled, err := ssrfProtectionEnabled()
	return err != nil || enabled
}

// DownloadMarketURL performs a market download. When SSRF protection is
// enabled, URLs resolving to private or internal addresses are rejected
// (including on every redirect hop); when disabled, downloads proceed
// without address filtering.
func DownloadMarketURL(rawURL string, maxSize int64) ([]byte, error) {
	if err := validateMarketDownloadURL(rawURL); err != nil {
		return nil, err
	}
	protectionEnabled, err := ssrfProtectionEnabled()
	if err != nil {
		return nil, fmt.Errorf("unable to determine SSRF protection state: %w", err)
	}

	transport := http.DefaultTransport
	if protectionEnabled {
		transport = protectedMarketDownloadTransport
	}
	client := &http.Client{
		Timeout:   marketDownloadTimeout,
		Transport: transport,
		CheckRedirect: func(req *http.Request, via []*http.Request) error {
			if len(via) >= 10 {
				return errors.New("too many redirects")
			}
			return validateMarketDownloadURL(req.URL.String())
		},
	}

	resp, err := client.Get(rawURL)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("HTTP status %d", resp.StatusCode)
	}
	data, err := io.ReadAll(io.LimitReader(resp.Body, maxSize+1))
	if err != nil {
		return nil, err
	}
	if int64(len(data)) > maxSize {
		return nil, fmt.Errorf("response exceeds the %d byte limit", maxSize)
	}
	if len(data) == 0 {
		return nil, errors.New("empty response")
	}
	return data, nil
}

func validateMarketDownloadURL(rawURL string) error {
	parsed, err := url.Parse(rawURL)
	if err != nil || (parsed.Scheme != "http" && parsed.Scheme != "https") || parsed.Hostname() == "" || parsed.User != nil {
		return errors.New("only HTTP and HTTPS URLs are allowed")
	}
	return nil
}

func dialMarketAddress(ctx context.Context, network, address string) (net.Conn, error) {
	return outbound.DialChecked(ctx, network, address, true)
}

func resolveMarketIPs(ctx context.Context, host string) ([]net.IP, error) {
	return outbound.ResolveIPs(ctx, host)
}

func isBlockedMarketIP(ip net.IP) bool {
	return outbound.IsBlockedIP(ip)
}

func ssrfProtectionEnabled() (bool, error) {
	enabled, err := config.GetAs[bool](config.SSRFProtectionEnabledKey)
	if err == nil {
		return enabled, nil
	}
	if !errors.Is(err, gorm.ErrRecordNotFound) {
		return false, err
	}
	if err := config.Set(config.SSRFProtectionEnabledKey, false); err != nil {
		return false, err
	}
	return false, nil
}
