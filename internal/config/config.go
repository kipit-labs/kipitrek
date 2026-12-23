package config

import (
	"cmp"
	"fmt"
	"net/http"
	"net/netip"
	"net/url"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/kipit-labs/kipitid/accounts"
)

type Config struct {
	Port         string
	DatabaseURL  string
	CookieSecure bool
	MaxUploadMB  int64
	// RegistrationEnabled lets anyone create an account. When false, only
	// the first account can sign up and admins invite the others.
	RegistrationEnabled bool
	// RegistrationSet is whether REGISTRATION_ENABLED is set.
	RegistrationSet bool
	// RealIPHeader names the header a reverse proxy sets to the client's IP,
	// e.g. CF-Connecting-IP or X-Forwarded-For. Empty trusts no header.
	RealIPHeader string
	// TrustedProxies are the peers allowed to set RealIPHeader.
	TrustedProxies []netip.Prefix
	// AppURL is the public base URL, used in links sent by email.
	AppURL string
	// SMTP is nil when no mail server is configured: accounts then sign in
	// without verifying their email, and nothing is emailed.
	SMTP *SMTP
	// WeatherURL is the Open-Meteo historical API; empty turns weather off.
	// Its recent days come from forecast models until reanalysis replaces
	// them about five days later.
	WeatherURL string
	// RouterURL is a BRouter server's /brouter, which draws planned routes along paths by RouterProfile; empty (the
	// default) turns the route planner off.
	RouterURL, RouterProfile string
	// OIDC* is the OpenID Connect provider (kipitid) people sign in at; with no issuer, they sign in with passwords.
	OIDCIssuer, OIDCClientID, OIDCClientSecret string
	// LocalLoginOff (LOCAL_LOGIN=false) stops passwords signing in: the provider is the only way in.
	LocalLoginOff bool
	// SetupToken replaces the random token the first admin signs up with (printed in the log at start); empty keeps it
	// random.
	SetupToken string
	// SecretKey seals the authenticator apps' keys and signs the known-device cookies; empty turns authenticator apps
	// off.
	SecretKey string
	// AdminMFAOptional (ADMIN_MFA=false) lets admins without a second factor act as admins.
	AdminMFAOptional bool
	// AuditRetention is how long the audit log is kept (AUDIT_RETENTION_DAYS); accounts.KeepAudit for ever.
	AuditRetention time.Duration
}

type SMTP struct {
	Host     string
	Port     int
	Username string
	Password string
	From     string
	// Insecure (SMTP_INSECURE=true) sends in clear text to a server elsewhere that offers no STARTTLS.
	Insecure bool
}

func Load() (*Config, error) {
	c := &Config{
		Port:                getenv("PORT", "8080"),
		DatabaseURL:         os.Getenv("DATABASE_URL"),
		MaxUploadMB:         20,
		RegistrationEnabled: true,
	}
	if c.DatabaseURL == "" {
		return nil, fmt.Errorf("DATABASE_URL is required")
	}
	c.AppURL = getenv("APP_URL", "http://localhost:"+c.Port)
	if u, err := url.Parse(c.AppURL); err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
		return nil, fmt.Errorf("APP_URL must be an absolute http(s) URL")
	}
	if host := os.Getenv("SMTP_HOST"); host != "" {
		c.SMTP = &SMTP{
			Host:     host,
			Port:     587,
			Username: os.Getenv("SMTP_USERNAME"),
			Password: os.Getenv("SMTP_PASSWORD"),
			From:     os.Getenv("SMTP_FROM"),
			Insecure: os.Getenv("SMTP_INSECURE") == "true",
		}
		if c.SMTP.From == "" {
			return nil, fmt.Errorf("SMTP_FROM is required with SMTP_HOST")
		}
		if v := os.Getenv("SMTP_PORT"); v != "" {
			n, err := strconv.Atoi(v)
			if err != nil || n <= 0 || n > 65535 {
				return nil, fmt.Errorf("SMTP_PORT must be a valid port")
			}
			c.SMTP.Port = n
		}
	}
	c.WeatherURL = "https://archive-api.open-meteo.com/v1/archive"
	if v, ok := os.LookupEnv("WEATHER_URL"); ok {
		c.WeatherURL = strings.TrimSpace(v)
	}
	c.RouterURL = strings.TrimSpace(os.Getenv("ROUTER_URL"))
	c.RouterProfile = cmp.Or(strings.TrimSpace(os.Getenv("ROUTER_PROFILE")), "hiking-mountain")
	if u, err := url.Parse(c.RouterURL); c.RouterURL != "" && (err != nil || u.Host == "" || u.Scheme != "http" && u.Scheme != "https" || u.RawQuery != "") {
		return nil, fmt.Errorf("ROUTER_URL %q isn't a BRouter server's address, e.g. http://brouter:17777/brouter", c.RouterURL)
	}
	c.RealIPHeader = http.CanonicalHeaderKey(strings.TrimSpace(os.Getenv("REAL_IP_HEADER")))
	for _, v := range strings.Split(os.Getenv("TRUSTED_PROXIES"), ",") {
		if v = strings.TrimSpace(v); v == "" {
			continue
		}
		p, err := parsePrefix(v)
		if err != nil {
			return nil, fmt.Errorf("TRUSTED_PROXIES: %q is not an IP or CIDR", v)
		}
		c.TrustedProxies = append(c.TrustedProxies, p)
	}
	if c.RealIPHeader != "" && len(c.TrustedProxies) == 0 {
		return nil, fmt.Errorf("REAL_IP_HEADER needs TRUSTED_PROXIES, or any client could pick its IP")
	}
	if v := os.Getenv("COOKIE_SECURE"); v != "" {
		b, err := strconv.ParseBool(v)
		if err != nil {
			return nil, fmt.Errorf("COOKIE_SECURE: %w", err)
		}
		c.CookieSecure = b
	}
	if v := os.Getenv("REGISTRATION_ENABLED"); v != "" {
		b, err := strconv.ParseBool(v)
		if err != nil {
			return nil, fmt.Errorf("REGISTRATION_ENABLED: %w", err)
		}
		c.RegistrationEnabled, c.RegistrationSet = b, true
	}
	c.OIDCIssuer = strings.TrimRight(strings.TrimSpace(os.Getenv("OIDC_ISSUER")), "/")
	c.OIDCClientID, c.OIDCClientSecret = os.Getenv("OIDC_CLIENT_ID"), os.Getenv("OIDC_CLIENT_SECRET")
	if (c.OIDCIssuer == "") != (c.OIDCClientID == "") || (c.OIDCIssuer == "") != (c.OIDCClientSecret == "") {
		return nil, fmt.Errorf("OIDC_ISSUER, OIDC_CLIENT_ID and OIDC_CLIENT_SECRET go together")
	}
	if v := os.Getenv("LOCAL_LOGIN"); v != "" {
		b, err := strconv.ParseBool(v)
		if err != nil {
			return nil, fmt.Errorf("LOCAL_LOGIN: %w", err)
		}
		c.LocalLoginOff = !b
	}
	if c.LocalLoginOff && c.OIDCIssuer == "" {
		return nil, fmt.Errorf("LOCAL_LOGIN=false needs OIDC_ISSUER: no one could sign in")
	}
	c.SetupToken, c.SecretKey = strings.TrimSpace(os.Getenv("SETUP_TOKEN")), strings.TrimSpace(os.Getenv("SECRET_KEY"))
	// Only "false" itself: a typo leaves the second factor asked for.
	c.AdminMFAOptional = strings.TrimSpace(os.Getenv("ADMIN_MFA")) == "false"
	days, err := strconv.Atoi(getenv("AUDIT_RETENTION_DAYS", "365"))
	if err != nil || days < 0 || days > 36500 {
		return nil, fmt.Errorf("AUDIT_RETENTION_DAYS must be a number of days, or 0 to keep the audit log for ever")
	}
	if c.AuditRetention = time.Duration(days) * 24 * time.Hour; days == 0 {
		c.AuditRetention = accounts.KeepAudit
	}
	if v := os.Getenv("MAX_UPLOAD_MB"); v != "" {
		n, err := strconv.ParseInt(v, 10, 64)
		if err != nil || n <= 0 {
			return nil, fmt.Errorf("MAX_UPLOAD_MB must be a positive integer")
		}
		c.MaxUploadMB = n
	}
	return c, nil
}

// parsePrefix reads a CIDR, or a single IP as a one-address prefix.
func parsePrefix(s string) (netip.Prefix, error) {
	if strings.Contains(s, "/") {
		p, err := netip.ParsePrefix(s)
		return p.Masked(), err
	}
	a, err := netip.ParseAddr(s)
	if err != nil {
		return netip.Prefix{}, err
	}
	return netip.PrefixFrom(a.Unmap(), a.Unmap().BitLen()), nil
}

func getenv(key, fallback string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return fallback
}
