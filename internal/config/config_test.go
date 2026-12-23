package config

import (
	"net/netip"
	"testing"
	"time"

	"github.com/kipit-labs/kipitid/accounts"
)

func TestLoadProxies(t *testing.T) {
	t.Setenv("DATABASE_URL", "postgres://x")
	t.Setenv("REAL_IP_HEADER", "cf-connecting-ip")
	t.Setenv("TRUSTED_PROXIES", " 10.42.0.0/16 , 192.168.1.7,::1 ")
	c, err := Load()
	if err != nil {
		t.Fatal(err)
	}
	want := []netip.Prefix{
		netip.MustParsePrefix("10.42.0.0/16"),
		netip.MustParsePrefix("192.168.1.7/32"),
		netip.MustParsePrefix("::1/128"),
	}
	if c.RealIPHeader != "Cf-Connecting-Ip" || len(c.TrustedProxies) != len(want) {
		t.Fatalf("header %q, proxies %v", c.RealIPHeader, c.TrustedProxies)
	}
	for i := range want {
		if c.TrustedProxies[i] != want[i] {
			t.Errorf("proxy %d = %v, want %v", i, c.TrustedProxies[i], want[i])
		}
	}
}

func TestLoadRejects(t *testing.T) {
	for name, env := range map[string]map[string]string{
		"header without proxies": {"REAL_IP_HEADER": "X-Forwarded-For"},
		"bad proxy":              {"REAL_IP_HEADER": "X-Forwarded-For", "TRUSTED_PROXIES": "10.0.0.0/33"},
		"smtp without from":      {"SMTP_HOST": "mail.example.com"},
	} {
		t.Run(name, func(t *testing.T) {
			t.Setenv("DATABASE_URL", "postgres://x")
			for k, v := range env {
				t.Setenv(k, v)
			}
			if _, err := Load(); err == nil {
				t.Error("expected an error")
			}
		})
	}
}

func TestLoadWithoutSMTP(t *testing.T) {
	t.Setenv("DATABASE_URL", "postgres://x")
	t.Setenv("SMTP_HOST", "")
	c, err := Load()
	if err != nil {
		t.Fatal(err)
	}
	if c.SMTP != nil || c.RealIPHeader != "" || c.TrustedProxies != nil {
		t.Errorf("config = %+v", c)
	}
}

// Only the word true lets email go in clear text.
func TestLoadSMTPInsecure(t *testing.T) {
	t.Setenv("DATABASE_URL", "postgres://x")
	t.Setenv("SMTP_HOST", "mail.example.com")
	t.Setenv("SMTP_FROM", "noreply@example.com")
	for v, want := range map[string]bool{"": false, "false": false, "1": false, "TRUE": false, "true": true} {
		t.Setenv("SMTP_INSECURE", v)
		if c, err := Load(); err != nil || c.SMTP.Insecure != want {
			t.Errorf("SMTP_INSECURE=%q: %+v, %v", v, c, err)
		}
	}
}

func TestLoadWeatherURL(t *testing.T) {
	t.Setenv("DATABASE_URL", "postgres://x")
	if c, err := Load(); err != nil || c.WeatherURL == "" {
		t.Fatalf("weather should default on: %q, %v", c.WeatherURL, err)
	}
	t.Setenv("WEATHER_URL", "")
	if c, err := Load(); err != nil || c.WeatherURL != "" {
		t.Fatalf("empty WEATHER_URL should turn weather off: %q, %v", c.WeatherURL, err)
	}
}

// Nothing goes to a router unless one is named.
func TestLoadRouterURL(t *testing.T) {
	t.Setenv("DATABASE_URL", "postgres://x")
	if c, err := Load(); err != nil || c.RouterURL != "" || c.RouterProfile != "hiking-mountain" {
		t.Fatalf("default router %q, %q, %v", c.RouterURL, c.RouterProfile, err)
	}
	t.Setenv("ROUTER_URL", "http://brouter:17777/brouter")
	t.Setenv("ROUTER_PROFILE", "trekking")
	if c, err := Load(); err != nil || c.RouterURL != "http://brouter:17777/brouter" || c.RouterProfile != "trekking" {
		t.Fatalf("router %+v, %v", c, err)
	}
	for _, bad := range []string{"brouter:17777", "ftp://brouter", "http://brouter/brouter?profile=x"} {
		t.Setenv("ROUTER_URL", bad)
		if _, err := Load(); err == nil {
			t.Errorf("ROUTER_URL %q taken", bad)
		}
	}
}

// The provider's three settings go together, and only a provider lets passwords go.
func TestLoadOIDC(t *testing.T) {
	t.Setenv("DATABASE_URL", "postgres://x")
	if c, err := Load(); err != nil || c.OIDCIssuer != "" || c.LocalLoginOff {
		t.Errorf("defaults: %+v %v", c, err)
	}
	t.Setenv("LOCAL_LOGIN", "false")
	if _, err := Load(); err == nil {
		t.Error("local login off with no provider")
	}
	t.Setenv("OIDC_ISSUER", "https://id.example.com/")
	if _, err := Load(); err == nil {
		t.Error("an issuer with no client")
	}
	t.Setenv("OIDC_CLIENT_ID", "kipitrek")
	t.Setenv("OIDC_CLIENT_SECRET", "secret")
	if c, err := Load(); err != nil || c.OIDCIssuer != "https://id.example.com" || c.OIDCClientID != "kipitrek" ||
		c.OIDCClientSecret != "secret" || !c.LocalLoginOff {
		t.Errorf("connected: %+v %v", c, err)
	}
	t.Setenv("LOCAL_LOGIN", "nope")
	if _, err := Load(); err == nil {
		t.Error("LOCAL_LOGIN that isn't a boolean")
	}
}

// Set or not matters with a sign-in provider: it is warned about only when someone set it.
func TestLoadRegistration(t *testing.T) {
	t.Setenv("DATABASE_URL", "postgres://x")
	for v, want := range map[string][2]bool{"": {true, false}, "true": {true, true}, "false": {false, true}} {
		t.Setenv("REGISTRATION_ENABLED", v)
		if c, err := Load(); err != nil || [2]bool{c.RegistrationEnabled, c.RegistrationSet} != want {
			t.Errorf("%q: %+v %v", v, c, err)
		}
	}
}

// Admins need a second factor unless ADMIN_MFA is exactly false: a typo must not open the admin pages.
func TestLoadAdminMFA(t *testing.T) {
	t.Setenv("DATABASE_URL", "postgres://x")
	for v, optional := range map[string]bool{"": false, "true": false, "flase": false, "0": false, "false": true} {
		t.Setenv("ADMIN_MFA", v)
		if c, err := Load(); err != nil || c.AdminMFAOptional != optional {
			t.Errorf("%q: %+v %v", v, c, err)
		}
	}
}

// The audit log is kept a year by default; what it deletes is gone, so a bad number stops the start.
func TestLoadAuditRetention(t *testing.T) {
	t.Setenv("DATABASE_URL", "postgres://x")
	for v, want := range map[string]time.Duration{"": 365 * 24 * time.Hour, "30": 30 * 24 * time.Hour, "0": accounts.KeepAudit} {
		t.Setenv("AUDIT_RETENTION_DAYS", v)
		if c, err := Load(); err != nil || c.AuditRetention != want {
			t.Errorf("%q: %+v %v", v, c, err)
		}
	}
	for _, bad := range []string{"-1", "2y", "1000000"} {
		t.Setenv("AUDIT_RETENTION_DAYS", bad)
		if _, err := Load(); err == nil {
			t.Errorf("AUDIT_RETENTION_DAYS %q taken", bad)
		}
	}
}
