// Package config loads runtime configuration from environment variables.
package config

import (
	"errors"
	"fmt"
	"os"
	"strings"
)

type Config struct {
	Env            string // "development" or "production"
	Port           string
	MongoURI       string
	MongoDB        string
	RedisURL       string
	JWTSecret      string
	StaticDir      string   // built frontend to serve; empty = API only
	CookieSecure   bool     // send cookies only over HTTPS
	TrustedProxies []string // CIDRs whose X-Forwarded-For we believe
}

func (c *Config) IsProduction() bool { return c.Env == "production" }

const devSecret = "dev-only-secret-do-not-use-in-production-0123456789"

func Load() (*Config, error) {
	cfg := &Config{
		Env:       getenv("APP_ENV", "development"),
		Port:      getenv("PORT", "8080"),
		MongoURI:  getenv("MONGO_URI", "mongodb://localhost:27017"),
		MongoDB:   getenv("MONGO_DB", "pulsepoll"),
		RedisURL:  getenv("REDIS_URL", "redis://localhost:6379/0"),
		JWTSecret: os.Getenv("JWT_SECRET"),
		StaticDir: os.Getenv("STATIC_DIR"),
	}

	cfg.CookieSecure = getenv("COOKIE_SECURE", boolString(cfg.IsProduction())) == "true"

	// By default trust only private network ranges: platform load balancers
	// (Render, Fly, Docker) live there, and a client can't spoof them.
	proxies := getenv("TRUSTED_PROXIES", "10.0.0.0/8,172.16.0.0/12,192.168.0.0/16,127.0.0.1/32,::1/128")
	for _, p := range strings.Split(proxies, ",") {
		if p = strings.TrimSpace(p); p != "" {
			cfg.TrustedProxies = append(cfg.TrustedProxies, p)
		}
	}

	if cfg.JWTSecret == "" {
		if cfg.IsProduction() {
			return nil, errors.New("JWT_SECRET must be set in production")
		}
		cfg.JWTSecret = devSecret
	}
	if cfg.IsProduction() && len(cfg.JWTSecret) < 32 {
		return nil, fmt.Errorf("JWT_SECRET must be at least 32 characters (got %d)", len(cfg.JWTSecret))
	}
	return cfg, nil
}

func getenv(key, fallback string) string {
	if v := strings.TrimSpace(os.Getenv(key)); v != "" {
		return v
	}
	return fallback
}

func boolString(b bool) string {
	if b {
		return "true"
	}
	return "false"
}
