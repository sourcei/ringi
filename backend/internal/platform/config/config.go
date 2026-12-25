// Package config loads process configuration from environment variables.
package config

import (
	"encoding/base64"
	"errors"
	"fmt"
	"net/netip"
	"net/url"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/sourcei/ringi/backend/internal/platform/storage"
)

// Config holds settings shared by the api and worker binaries.
type Config struct {
	Env         string // "development" or "production"
	HTTPAddr    string
	MetricsAddr string
	LogLevel    string
	LogFormat   string // "json" or "text"

	// DatabaseURL connects as the application role (no BYPASSRLS).
	DatabaseURL string
	// MigrationDatabaseURL connects as the schema owner; used only by migrations.
	MigrationDatabaseURL string
	RedisAddr            string
	RedisPassword        string

	JWTSecret []byte
	// MasterKey wraps per-tenant field-encryption keys (32 bytes).
	MasterKey []byte
	// MasterKeyPrevious is the old master key during a rotation (optional).
	MasterKeyPrevious []byte
	AccessTokenTTL    time.Duration
	RefreshTokenTTL   time.Duration

	// BaseDomain enables tenant resolution from subdomains, e.g. "ringi.example"
	// resolves "acme.ringi.example" to tenant slug "acme". Empty disables it.
	BaseDomain string
	// DefaultTenant is the tenant slug used when none is given (single-tenant installs).
	DefaultTenant string

	Argon2 Argon2Params

	// PublicURL is the web app's address, used for links in emails.
	PublicURL string
	// SourceURL is where users get this server's source code (AGPL-3.0
	// section 13). Point it at your fork if you run a modified version.
	SourceURL string
	// SSOAllowPrivateIssuers lets organisations use an identity provider on a
	// private network address (and plain HTTP), such as an in-house Keycloak.
	// Off by default: issuer URLs come from organisation admins, and the
	// server must not be steered into calling internal services.
	SSOAllowPrivateIssuers bool
	SMTP                   SMTP
	Push                   Push

	// RateLimit turns request limits on (Redis-backed).
	RateLimit bool
	// LoginsPerMinute caps sign-in attempts per client address. Offices often
	// share one address, so this is generous; per-account limits stop guessing.
	LoginsPerMinute int
	// SignupsPerHour caps new organisations registered per client address.
	SignupsPerHour int
	// TrustedProxies are the reverse proxies whose X-Forwarded-For is believed.
	TrustedProxies []netip.Prefix

	Storage storage.Config
	// MaxUploadBytes caps one uploaded file.
	MaxUploadBytes int64
}

// SMTP configures outgoing email. An empty Addr logs emails instead of
// sending them (development without a mail server).
type SMTP struct {
	Addr     string // host:port
	From     string
	Username string
	Password string
}

// Push configures web push (VAPID). Empty keys disable push.
type Push struct {
	PublicKey  string
	PrivateKey string
	// Subject is a mailto: or https: contact for push services.
	Subject string
}

// Enabled reports whether both keys are set.
func (p Push) Enabled() bool { return p.PublicKey != "" && p.PrivateKey != "" }

// Argon2Params configures argon2id password hashing.
type Argon2Params struct {
	MemoryKiB   uint32
	Iterations  uint32
	Parallelism uint8
}

// Load reads configuration from the environment and validates it.
func Load() (Config, error) {
	var errs []error
	c := Config{
		Env:                    env("RINGI_ENV", "development"),
		HTTPAddr:               env("RINGI_HTTP_ADDR", ":8080"),
		MetricsAddr:            env("RINGI_METRICS_ADDR", ":9090"),
		LogLevel:               env("RINGI_LOG_LEVEL", "info"),
		LogFormat:              env("RINGI_LOG_FORMAT", "json"),
		DatabaseURL:            os.Getenv("RINGI_DATABASE_URL"),
		MigrationDatabaseURL:   os.Getenv("RINGI_MIGRATION_DATABASE_URL"),
		RedisAddr:              env("RINGI_REDIS_ADDR", "localhost:6379"),
		RedisPassword:          os.Getenv("RINGI_REDIS_PASSWORD"),
		BaseDomain:             strings.ToLower(os.Getenv("RINGI_BASE_DOMAIN")),
		DefaultTenant:          os.Getenv("RINGI_DEFAULT_TENANT"),
		AccessTokenTTL:         envDuration("RINGI_ACCESS_TOKEN_TTL", 15*time.Minute, &errs),
		RefreshTokenTTL:        envDuration("RINGI_REFRESH_TOKEN_TTL", 30*24*time.Hour, &errs),
		PublicURL:              strings.TrimRight(env("RINGI_PUBLIC_URL", "http://localhost:3000"), "/"),
		SourceURL:              env("RINGI_SOURCE_URL", "https://github.com/sourcei/ringi"),
		SSOAllowPrivateIssuers: envBool("RINGI_SSO_ALLOW_PRIVATE_ISSUERS", false, &errs),
		SMTP: SMTP{
			Addr:     os.Getenv("RINGI_SMTP_ADDR"),
			From:     env("RINGI_SMTP_FROM", "Ringi <no-reply@ringi.local>"),
			Username: os.Getenv("RINGI_SMTP_USERNAME"),
			Password: os.Getenv("RINGI_SMTP_PASSWORD"),
		},
		RateLimit:       envBool("RINGI_RATE_LIMIT", true, &errs),
		LoginsPerMinute: envInt("RINGI_RATE_LIMIT_LOGINS_PER_MINUTE", 60, &errs),
		SignupsPerHour:  envInt("RINGI_RATE_LIMIT_SIGNUPS_PER_HOUR", 10, &errs),
		Push: Push{
			PublicKey:  os.Getenv("RINGI_VAPID_PUBLIC_KEY"),
			PrivateKey: os.Getenv("RINGI_VAPID_PRIVATE_KEY"),
			Subject:    os.Getenv("RINGI_VAPID_SUBJECT"),
		},
		Storage: storage.Config{
			Driver:    env("RINGI_STORAGE_DRIVER", "local"),
			Dir:       env("RINGI_STORAGE_DIR", "./data/files"),
			Endpoint:  os.Getenv("RINGI_S3_ENDPOINT"),
			Bucket:    os.Getenv("RINGI_S3_BUCKET"),
			Region:    os.Getenv("RINGI_S3_REGION"),
			AccessKey: os.Getenv("RINGI_S3_ACCESS_KEY"),
			SecretKey: os.Getenv("RINGI_S3_SECRET_KEY"),
			UseSSL:    envBool("RINGI_S3_USE_SSL", true, &errs),
		},
		MaxUploadBytes: int64(envInt("RINGI_MAX_UPLOAD_MB", 10, &errs)) << 20,
		Argon2: Argon2Params{
			MemoryKiB:   uint32(envInt("RINGI_ARGON2_MEMORY_KIB", 64*1024, &errs)),
			Iterations:  uint32(envInt("RINGI_ARGON2_ITERATIONS", 1, &errs)),
			Parallelism: uint8(envInt("RINGI_ARGON2_PARALLELISM", 4, &errs)),
		},
	}
	if c.DatabaseURL == "" {
		errs = append(errs, errors.New("RINGI_DATABASE_URL is required"))
	}
	if u, err := url.Parse(c.SourceURL); err != nil || (u.Scheme != "https" && u.Scheme != "http") || u.Host == "" {
		errs = append(errs, errors.New("RINGI_SOURCE_URL must be an http(s) address"))
	}
	if tp, err := parsePrefixes(os.Getenv("RINGI_TRUSTED_PROXIES")); err != nil {
		errs = append(errs, fmt.Errorf("RINGI_TRUSTED_PROXIES: %w", err))
	} else {
		c.TrustedProxies = tp
	}
	if (c.Push.PublicKey == "") != (c.Push.PrivateKey == "") {
		errs = append(errs, errors.New("set both RINGI_VAPID_PUBLIC_KEY and RINGI_VAPID_PRIVATE_KEY, or neither"))
	}
	if c.Push.Subject == "" {
		c.Push.Subject = c.PublicURL
	}
	secret, err := base64.StdEncoding.DecodeString(os.Getenv("RINGI_JWT_SECRET"))
	switch {
	case err != nil:
		errs = append(errs, errors.New("RINGI_JWT_SECRET must be base64"))
	case len(secret) < 32:
		errs = append(errs, errors.New("RINGI_JWT_SECRET must decode to at least 32 bytes (openssl rand -base64 48)"))
	}
	c.JWTSecret = secret
	master, err := base64.StdEncoding.DecodeString(os.Getenv("RINGI_MASTER_KEY"))
	if err != nil || len(master) != 32 {
		errs = append(errs, errors.New("RINGI_MASTER_KEY must be 32 bytes, base64 encoded (openssl rand -base64 32)"))
	}
	c.MasterKey = master
	if v := os.Getenv("RINGI_MASTER_KEY_PREVIOUS"); v != "" {
		prev, err := base64.StdEncoding.DecodeString(v)
		if err != nil || len(prev) != 32 {
			errs = append(errs, errors.New("RINGI_MASTER_KEY_PREVIOUS must be base64 of exactly 32 bytes"))
		}
		c.MasterKeyPrevious = prev
	}
	return c, errors.Join(errs...)
}

// LoadMigrations reads only what the migrate command needs.
func LoadMigrations() (string, error) {
	u := os.Getenv("RINGI_MIGRATION_DATABASE_URL")
	if u == "" {
		return "", errors.New("RINGI_MIGRATION_DATABASE_URL is required")
	}
	return u, nil
}

// IsProduction reports whether the process runs in production mode.
func (c Config) IsProduction() bool { return c.Env == "production" }

func env(key, def string) string {
	if v, ok := os.LookupEnv(key); ok && v != "" {
		return v
	}
	return def
}

func envInt(key string, def int, errs *[]error) int {
	v := os.Getenv(key)
	if v == "" {
		return def
	}
	n, err := strconv.Atoi(v)
	if err != nil || n <= 0 {
		*errs = append(*errs, fmt.Errorf("%s must be a positive integer", key))
		return def
	}
	return n
}

func envBool(key string, def bool, errs *[]error) bool {
	v := os.Getenv(key)
	if v == "" {
		return def
	}
	b, err := strconv.ParseBool(v)
	if err != nil {
		*errs = append(*errs, fmt.Errorf("%s must be a boolean", key))
		return def
	}
	return b
}

func envDuration(key string, def time.Duration, errs *[]error) time.Duration {
	v := os.Getenv(key)
	if v == "" {
		return def
	}
	d, err := time.ParseDuration(v)
	if err != nil || d <= 0 {
		*errs = append(*errs, fmt.Errorf("%s must be a positive duration like 15m", key))
		return def
	}
	return d
}

// parsePrefixes parses comma-separated CIDRs or single addresses.
func parsePrefixes(v string) ([]netip.Prefix, error) {
	var out []netip.Prefix
	for _, f := range strings.Split(v, ",") {
		f = strings.TrimSpace(f)
		if f == "" {
			continue
		}
		if !strings.Contains(f, "/") {
			a, err := netip.ParseAddr(f)
			if err != nil {
				return nil, err
			}
			out = append(out, netip.PrefixFrom(a, a.BitLen()))
			continue
		}
		p, err := netip.ParsePrefix(f)
		if err != nil {
			return nil, err
		}
		out = append(out, p.Masked())
	}
	return out, nil
}
