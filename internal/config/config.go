// Package config loads server configuration from the environment.
//
// Every setting is an environment variable prefixed with LORVIK_. There are
// no config files and no flags for the server: the same binary runs
// self-hosted and in the cloud, differing only by environment.
package config

import (
	"context"
	"encoding/base64"
	"errors"
	"fmt"
	"net/netip"
	"strings"
	"time"

	"github.com/sethvargo/go-envconfig"
)

// Server holds all lorvikd settings.
type Server struct {
	// HTTPAddr is the listen address, for example ":8080".
	HTTPAddr string `env:"HTTP_ADDR, default=:8080"`
	// DatabaseURL selects a local SQLite file or a PostgreSQL connection.
	DatabaseURL string `env:"DATABASE_URL"`
	// LogLevel is one of debug, info, warn, error.
	LogLevel string `env:"LOG_LEVEL, default=info"`
	// LogFormat is text or json.
	LogFormat string `env:"LOG_FORMAT, default=text"`
	// ShutdownTimeout bounds graceful shutdown.
	ShutdownTimeout time.Duration `env:"SHUTDOWN_TIMEOUT, default=15s"`
	// AutoMigrate runs pending migrations when serve starts. Off by default so
	// upgrades are a deliberate `lorvikd migrate up`.
	AutoMigrate bool `env:"AUTO_MIGRATE, default=false"`
	// DevUIProxy, when set, proxies non-API requests to a Vite dev server
	// (for example http://localhost:5173) instead of serving the embedded UI.
	DevUIProxy string `env:"DEV_UI_PROXY"`
	// AuthPassword enables POST /login with a username and password. It is
	// meant for development and self-hosting; off by default.
	AuthPassword bool `env:"AUTH_PASSWORD, default=false"`
	// GitHubClientID and GitHubClientSecret are the GitHub OAuth app's
	// credentials; GitHub sign-in is on when both are set.
	GitHubClientID     string `env:"GITHUB_CLIENT_ID"`
	GitHubClientSecret string `env:"GITHUB_CLIENT_SECRET"`
	// PublicURL is the externally visible base URL, for example
	// https://lorvik.example.com. Empty derives it from each request.
	PublicURL string `env:"PUBLIC_URL"`
	// TrustedProxies lists the reverse proxies in front of the server, as IP
	// addresses or CIDR ranges. A request from one of them takes its client
	// address from X-Forwarded-For; from anyone else the header is ignored,
	// since a client could write whatever address it liked into it. Empty
	// means the peer of the connection is the client.
	TrustedProxies []string `env:"TRUSTED_PROXIES"`
	// VAPIDPublicKey, VAPIDPrivateKey and VAPIDSubject configure Web Push
	// (RFC 8292). When the keypair is unset, lorvikd generates one on first
	// use and persists it in server_keys.
	VAPIDPublicKey  string `env:"VAPID_PUBLIC_KEY"`
	VAPIDPrivateKey string `env:"VAPID_PRIVATE_KEY"`
	VAPIDSubject    string `env:"VAPID_SUBJECT, default=mailto:admin@lorvik.local"`
	// AllowInsecureWebhooks disables private/loopback SSRF filtering for
	// outbound webhooks. Off by default; meant for local development or
	// self-hosted internal networks.
	AllowInsecureWebhooks bool `env:"ALLOW_INSECURE_WEBHOOKS, default=false"`
}

// Proxies is TrustedProxies as prefixes. The error names the variable only:
// an operator's network layout does not belong in a log.
func (c Server) Proxies() ([]netip.Prefix, error) {
	var out []netip.Prefix
	for _, s := range c.TrustedProxies {
		s = strings.TrimSpace(s)
		if s == "" {
			continue
		}
		p, err := netip.ParsePrefix(s)
		if err != nil {
			a, aerr := netip.ParseAddr(s)
			if aerr != nil {
				return nil, fmt.Errorf("%sTRUSTED_PROXIES: must be a comma-separated list of IP addresses or CIDR ranges", Prefix)
			}
			p = netip.PrefixFrom(a, a.BitLen())
		}
		// Peers are compared as plain IPv4, so a range written in the
		// IPv4-mapped form (::ffff:10.0.0.0/104) is read as its IPv4 range.
		if a := p.Addr(); a.Is4In6() && p.Bits() >= 96 {
			p = netip.PrefixFrom(a.Unmap(), p.Bits()-96)
		}
		if p.Bits() == 0 {
			return nil, fmt.Errorf("%sTRUSTED_PROXIES: a range that covers every address would believe X-Forwarded-For from anyone; list the proxies", Prefix)
		}
		out = append(out, p.Masked())
	}
	return out, nil
}

// GitHubEnabled reports whether GitHub sign-in is configured.
func (c Server) GitHubEnabled() bool {
	return c.GitHubClientID != "" && c.GitHubClientSecret != ""
}

// Prefix is prepended to every variable name.
const Prefix = "LORVIK_"

// Load reads the server configuration from the process environment.
func Load(ctx context.Context) (Server, error) {
	return load(ctx, envconfig.OsLookuper())
}

// LoadFrom reads configuration from an arbitrary lookuper. Tests use it with
// envconfig.MapLookuper so they can run in parallel without t.Setenv.
func LoadFrom(ctx context.Context, l envconfig.Lookuper) (Server, error) {
	return load(ctx, l)
}

func load(ctx context.Context, l envconfig.Lookuper) (Server, error) {
	var cfg Server
	err := envconfig.ProcessWith(ctx, &envconfig.Config{
		Target:   &cfg,
		Lookuper: envconfig.PrefixLookuper(Prefix, l),
	})
	if err != nil {
		return Server{}, fmt.Errorf("read environment: %w", err)
	}
	if cfg.DatabaseURL == "" {
		cfg.DatabaseURL = "sqlite:lorvik.db"
	}
	if err := cfg.validate(); err != nil {
		return Server{}, err
	}
	return cfg, nil
}

func (c Server) validate() error {
	var errs []error
	switch c.LogLevel {
	case "debug", "info", "warn", "error":
	default:
		errs = append(errs, fmt.Errorf("%sLOG_LEVEL: %q is not one of debug, info, warn, error", Prefix, c.LogLevel))
	}
	switch c.LogFormat {
	case "text", "json":
	default:
		errs = append(errs, fmt.Errorf("%sLOG_FORMAT: %q is not text or json", Prefix, c.LogFormat))
	}
	if c.ShutdownTimeout <= 0 {
		errs = append(errs, fmt.Errorf("%sSHUTDOWN_TIMEOUT: must be positive", Prefix))
	}
	if _, err := c.Proxies(); err != nil {
		errs = append(errs, err)
	}
	if (c.VAPIDPublicKey == "") != (c.VAPIDPrivateKey == "") {
		errs = append(errs, fmt.Errorf("%sVAPID_PUBLIC_KEY and %sVAPID_PRIVATE_KEY: must both be set or both be empty", Prefix, Prefix))
	} else if c.VAPIDPublicKey != "" {
		pubBytes, pubErr := base64.RawURLEncoding.DecodeString(c.VAPIDPublicKey)
		privBytes, privErr := base64.RawURLEncoding.DecodeString(c.VAPIDPrivateKey)
		if pubErr != nil || len(pubBytes) != 65 || pubBytes[0] != 0x04 {
			errs = append(errs, fmt.Errorf("%sVAPID_PUBLIC_KEY: must be a 65-byte uncompressed P-256 point in base64url", Prefix))
		}
		if privErr != nil || len(privBytes) != 32 {
			errs = append(errs, fmt.Errorf("%sVAPID_PRIVATE_KEY: must be a 32-byte P-256 scalar in base64url", Prefix))
		}
	}
	return errors.Join(errs...)
}
