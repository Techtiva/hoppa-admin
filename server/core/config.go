package core

import (
	"errors"
	"fmt"
	"net/url"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/go-sql-driver/mysql"
)

// Config is the complete server configuration, read from environment variables.
type Config struct {
	ListenAddr  string
	PublicURL   *url.URL
	DataDir     string
	TLSCertFile string
	TLSKeyFile  string
	DBDSN       string
	EnrollKey   string
	InternalKey string // shared with the Next.js console (OIDC sign-in, settings); encrypts stored secrets
	SessionTTL  time.Duration
	TrustProxy  bool
	BrandDir    string // the organisation's brand folder (brand.json, locales/), shared with the console
	NodeID      string // set to run several nodes behind a load balancer
	NodeURL     string // this node's private address, reachable from the other nodes
}

func env(key, def string) string {
	if v := strings.TrimSpace(os.Getenv(key)); v != "" {
		return v
	}
	return def
}

func envBool(key string, def bool) bool {
	v := strings.ToLower(env(key, ""))
	switch v {
	case "1", "true", "yes", "on":
		return true
	case "0", "false", "no", "off":
		return false
	}
	return def
}

// LoadConfig reads the configuration from the environment.
func LoadConfig() (*Config, error) {
	c := &Config{
		ListenAddr:  env("LISTEN_ADDR", ":8080"),
		DataDir:     env("DATA_DIR", "/data"),
		TLSCertFile: env("TLS_CERT_FILE", ""),
		TLSKeyFile:  env("TLS_KEY_FILE", ""),
		EnrollKey:   env("ENROLL_KEY", ""),
		InternalKey: env("INTERNAL_KEY", ""),
		TrustProxy:  envBool("TRUST_PROXY", false),
		BrandDir:    env("BRAND_DIR", ""),
		NodeID:      env("NODE_ID", ""),
		NodeURL:     strings.TrimRight(env("NODE_URL", ""), "/"),
	}

	pub := env("PUBLIC_URL", "")
	if pub == "" {
		return nil, errors.New("PUBLIC_URL is required (e.g. https://admin.exempelkommun.se)")
	}
	u, err := url.Parse(strings.TrimRight(pub, "/"))
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
		return nil, fmt.Errorf("PUBLIC_URL %q is not a valid http(s) URL", pub)
	}
	c.PublicURL = u

	// Optional: the shared enrollment key can also be set in Administration > Clients.
	if c.EnrollKey != "" && len(c.EnrollKey) < 16 {
		return nil, errors.New("ENROLL_KEY must be at least 16 characters")
	}

	hours, err := strconv.Atoi(env("SESSION_HOURS", "10"))
	if err != nil || hours < 1 {
		return nil, errors.New("SESSION_HOURS must be a positive integer")
	}
	c.SessionTTL = time.Duration(hours) * time.Hour

	if dsn := env("DB_DSN", ""); dsn != "" {
		c.DBDSN = dsn
	} else {
		mc := mysql.NewConfig()
		mc.User = env("DB_USER", "hoppa")
		mc.Passwd = env("DB_PASSWORD", "")
		mc.Net = "tcp"
		mc.Addr = env("DB_HOST", "mariadb") + ":" + env("DB_PORT", "3306")
		mc.DBName = env("DB_NAME", "hoppa")
		mc.ParseTime = true
		mc.Loc = time.UTC
		mc.Params = map[string]string{"charset": "utf8mb4"}
		c.DBDSN = mc.FormatDSN()
	}

	if len(c.InternalKey) < 32 {
		return nil, errors.New("INTERNAL_KEY is required and must be at least 32 characters (openssl rand -base64 48)")
	}

	return c, nil
}

// SecureCookies reports whether cookies must carry the Secure flag.
func (c *Config) SecureCookies() bool { return c.PublicURL.Scheme == "https" }
