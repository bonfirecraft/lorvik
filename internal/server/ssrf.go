package server

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"strings"
	"time"
)

var blockedIPPrefixes = []netip.Prefix{
	netip.MustParsePrefix("0.0.0.0/8"),      // "this" network (routes locally on Linux)
	netip.MustParsePrefix("100.64.0.0/10"),  // carrier-grade NAT
	netip.MustParsePrefix("192.0.0.0/24"),   // IETF protocol assignments
	netip.MustParsePrefix("198.18.0.0/15"),  // benchmarking
	netip.MustParsePrefix("240.0.0.0/4"),    // reserved / broadcast
	netip.MustParsePrefix("64:ff9b::/96"),   // NAT64 well-known prefix
	netip.MustParsePrefix("64:ff9b:1::/48"), // NAT64 local-use prefix
}

var errBlockedDestination = errors.New("outbound destination address is not allowed")

const outboundTimeout = 10 * time.Second

// outboundHTTPClient builds an HTTP client with SSRF protection (validating
// resolved IPs before dialing) and disabled redirects so a webhook cannot
// redirect to an internal address.
func outboundHTTPClient(allowInsecure bool) *http.Client {
	dialer := &net.Dialer{Timeout: 5 * time.Second, KeepAlive: 30 * time.Second}
	transport := &http.Transport{
		Proxy:               nil,
		MaxIdleConns:        16,
		IdleConnTimeout:     30 * time.Second,
		TLSHandshakeTimeout: 5 * time.Second,
		DialContext: func(ctx context.Context, network, addr string) (net.Conn, error) {
			if allowInsecure {
				return dialer.DialContext(ctx, network, addr)
			}
			host, port, err := net.SplitHostPort(addr)
			if err != nil {
				return nil, err
			}
			ips, err := net.DefaultResolver.LookupNetIP(ctx, "ip", host)
			if err != nil {
				return nil, err
			}
			for _, ip := range ips {
				if isPrivateOrBlockedIP(ip) {
					return nil, fmt.Errorf("%w: %s", errBlockedDestination, ip)
				}
			}
			if len(ips) == 0 {
				return nil, fmt.Errorf("%w: no addresses resolved", errBlockedDestination)
			}
			return dialer.DialContext(ctx, network, net.JoinHostPort(ips[0].String(), port))
		},
	}
	return &http.Client{
		Timeout:   outboundTimeout,
		Transport: transport,
		CheckRedirect: func(*http.Request, []*http.Request) error {
			return http.ErrUseLastResponse
		},
	}
}

// checkOutboundURL checks URL scheme and host against SSRF rules before saving
// or firing a webhook or push endpoint.
func checkOutboundURL(rawURL string, allowInsecure bool) error {
	u, err := url.Parse(rawURL)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
		return invalidField("url", "must be an http or https URL")
	}
	if allowInsecure {
		return nil
	}
	host := strings.TrimSuffix(strings.ToLower(u.Hostname()), ".")
	if host == "localhost" || host == "localhost.localdomain" || strings.HasSuffix(host, ".localhost") {
		return invalidField("url", "localhost destinations are blocked unless LORVIK_ALLOW_INSECURE_WEBHOOKS is enabled")
	}
	if ip, err := netip.ParseAddr(host); err == nil {
		if isPrivateOrBlockedIP(ip) {
			return invalidField("url", "private or loopback IP addresses are blocked unless LORVIK_ALLOW_INSECURE_WEBHOOKS is enabled")
		}
	}
	return nil
}

func isPrivateOrBlockedIP(ip netip.Addr) bool {
	ip = ip.Unmap()
	if ip.IsLoopback() || ip.IsPrivate() || ip.IsLinkLocalUnicast() || ip.IsLinkLocalMulticast() ||
		ip.IsMulticast() || ip.IsUnspecified() || ip.IsInterfaceLocalMulticast() {
		return true
	}
	for _, p := range blockedIPPrefixes {
		if p.Contains(ip) {
			return true
		}
	}
	return false
}
