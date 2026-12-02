package config

import (
	"strings"
	"testing"
	"time"
)

func validAuthConfig() AuthConfig {
	return AuthConfig{
		AccessSecret:  strings.Repeat("a", minSecretLength),
		RefreshSecret: strings.Repeat("b", minSecretLength),
		AccessTTL:     defaultAccessTTL,
		RefreshTTL:    defaultRefreshTTL,
	}
}

func TestAuthConfigValidate_ValidConfig_ReturnsNil(t *testing.T) {
	if err := validAuthConfig().Validate(); err != nil {
		t.Fatalf("Validate() error = %v, want nil", err)
	}
}

func TestAuthConfigValidate_InvalidConfig_ReturnsError(t *testing.T) {
	tests := []struct {
		name   string
		mutate func(*AuthConfig)
		want   string
	}{
		{"short access secret", func(c *AuthConfig) { c.AccessSecret = "short" }, "JWT_SECRET"},
		{"short refresh secret", func(c *AuthConfig) { c.RefreshSecret = "" }, "JWT_REFRESH_SECRET"},
		{"same secrets", func(c *AuthConfig) { c.RefreshSecret = c.AccessSecret }, "must differ"},
		{"invalid access ttl", func(c *AuthConfig) { c.AccessTTL = 0 }, "JWT_ACCESS_TTL"},
		{"refresh shorter than access", func(c *AuthConfig) { c.RefreshTTL = time.Minute }, "JWT_REFRESH_TTL"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			cfg := validAuthConfig()
			tt.mutate(&cfg)
			err := cfg.Validate()
			if err == nil || !strings.Contains(err.Error(), tt.want) {
				t.Fatalf("Validate() error = %v, want it to mention %q", err, tt.want)
			}
		})
	}
}

func TestLoad_DurationEnv_ParsesOrFallsBack(t *testing.T) {
	t.Setenv("JWT_ACCESS_TTL", "")
	t.Setenv("JWT_REFRESH_TTL", "not-a-duration")

	cfg := Load()
	if cfg.Auth.AccessTTL != defaultAccessTTL {
		t.Fatalf("AccessTTL = %v, want default %v", cfg.Auth.AccessTTL, defaultAccessTTL)
	}
	if cfg.Auth.RefreshTTL != 0 {
		t.Fatalf("RefreshTTL = %v, want 0 for an invalid value", cfg.Auth.RefreshTTL)
	}
}

func TestLoad_TrustedProxies_SplitsAndTrims(t *testing.T) {
	t.Setenv("TRUSTED_PROXIES", " 10.0.0.1 , ,192.168.0.0/16 ")

	got := Load().TrustedProxies
	if len(got) != 2 || got[0] != "10.0.0.1" || got[1] != "192.168.0.0/16" {
		t.Fatalf("TrustedProxies = %q, want [10.0.0.1 192.168.0.0/16]", got)
	}
}

func TestLoad_NoTrustedProxies_ReturnsEmpty(t *testing.T) {
	t.Setenv("TRUSTED_PROXIES", "")

	if got := Load().TrustedProxies; len(got) != 0 {
		t.Fatalf("TrustedProxies = %q, want empty", got)
	}
}

func setStorageEnv(t *testing.T) {
	t.Helper()
	t.Setenv("S3_ENDPOINT", "garage:3900")
	t.Setenv("S3_USE_SSL", "false")
	t.Setenv("S3_PUBLIC_URL", "")
	t.Setenv("S3_REGION", "garage")
	t.Setenv("S3_BUCKET", "traily")
	t.Setenv("S3_ACCESS_KEY", "GK0123456789abcdef01234567")
	t.Setenv("S3_SECRET_KEY", "secret")
	t.Setenv("PHOTO_RETENTION_INTERVAL", "")
}

func TestLoad_Storage_RetentionInterval(t *testing.T) {
	setStorageEnv(t)
	if got := Load().Storage.RetentionInterval; got != defaultRetentionInterval {
		t.Errorf("default RetentionInterval = %v, want %v", got, defaultRetentionInterval)
	}

	t.Setenv("PHOTO_RETENTION_INTERVAL", "15m")
	if got := Load().Storage.RetentionInterval; got != 15*time.Minute {
		t.Errorf("RetentionInterval = %v, want 15m", got)
	}

	t.Setenv("PHOTO_RETENTION_INTERVAL", "soon")
	if err := Load().Storage.Validate(); err == nil || !strings.Contains(err.Error(), "PHOTO_RETENTION_INTERVAL") {
		t.Errorf("Validate() error = %v, want PHOTO_RETENTION_INTERVAL rejected", err)
	}
}

func TestLoad_Storage_BuildsEndpointAndDefaultsPublicURL(t *testing.T) {
	setStorageEnv(t)

	cfg := Load().Storage

	if cfg.Endpoint != "http://garage:3900" {
		t.Errorf("Endpoint = %q, want http://garage:3900", cfg.Endpoint)
	}
	if cfg.PublicURL != cfg.Endpoint {
		t.Errorf("PublicURL = %q, want it to default to the endpoint", cfg.PublicURL)
	}
	if err := cfg.Validate(); err != nil {
		t.Errorf("Validate() error = %v", err)
	}
}

func TestLoad_Storage_SSLAndPublicURL(t *testing.T) {
	setStorageEnv(t)
	t.Setenv("S3_USE_SSL", "true")
	t.Setenv("S3_PUBLIC_URL", "https://storage.traily.app")

	cfg := Load().Storage

	if cfg.Endpoint != "https://garage:3900" {
		t.Errorf("Endpoint = %q, want https://garage:3900", cfg.Endpoint)
	}
	if cfg.PublicURL != "https://storage.traily.app" {
		t.Errorf("PublicURL = %q, want the configured one", cfg.PublicURL)
	}
}

func TestStorageConfigValidate_MissingValues_NamesThem(t *testing.T) {
	setStorageEnv(t)
	t.Setenv("S3_ENDPOINT", "")
	t.Setenv("S3_SECRET_KEY", "")

	err := Load().Storage.Validate()

	if err == nil {
		t.Fatal("Validate() = nil, want an error")
	}
	for _, name := range []string{"S3_ENDPOINT", "S3_SECRET_KEY"} {
		if !strings.Contains(err.Error(), name) {
			t.Errorf("error %q does not name %s", err, name)
		}
	}
	if strings.Contains(err.Error(), "S3_BUCKET") {
		t.Errorf("error %q names a set variable", err)
	}
}

func TestLoad_CORSAllowedOrigins_SplitsAndTrims(t *testing.T) {
	t.Setenv("CORS_ALLOWED_ORIGINS", " http://localhost:8081 , ,https://app.traily.dev ")

	got := Load().CORSAllowedOrigins

	if len(got) != 2 || got[0] != "http://localhost:8081" || got[1] != "https://app.traily.dev" {
		t.Fatalf("CORSAllowedOrigins = %q", got)
	}
}
