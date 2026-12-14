package config

import (
	"encoding/base64"
	"errors"
	"fmt"
	"net"
	"net/url"
	"os"
	"strconv"
	"strings"
)

type Config struct {
	TablePrefix                                            string
	TrustedProxies                                         []string
	PasswordBlocklist                                      string
	Origin, Address, Driver, DSN, DataDir                  string
	Development                                            bool
	Projects                                               int
	UserBytes, TotalBytes, ImageBytes, VideoBytes, MinFree int64
	SMTPHost, SMTPPort, SMTPUser, SMTPPassword, SMTPFrom   string
	SMTPSecurity                                           string
	APIKeyEncryptionKey                                    []byte
	TemporaryMediaServiceKey                               string
}

// Env 返回进程环境变量，未设置时使用默认值。
func Env(k, d string) string {
	if v := os.Getenv(k); v != "" {
		return v
	}
	return d
}
func number(k string, d int64) int64 {
	n, e := strconv.ParseInt(Env(k, strconv.FormatInt(d, 10)), 10, 64)
	if e != nil || n <= 0 {
		panic("invalid " + k)
	}
	return n
}

// Load 读取并校验 Studio 的环境配置。
func Load() (Config, error) {
	c := Config{Origin: Env("APP_ORIGIN", "http://localhost:3000"), Address: ":" + Env("PORT", "8080"), Driver: Env("DATABASE_DRIVER", "sqlite"), DSN: Env("DATABASE_DSN", "data/studio.db"), DataDir: Env("DATA_DIR", "data"), Development: os.Getenv("DEVELOPMENT") == "true", Projects: int(number("MAX_CLOUD_PROJECTS", 5)), UserBytes: number("USER_STORAGE_MB", 50) << 20, TotalBytes: number("TOTAL_STORAGE_GB", 30) << 30, ImageBytes: number("IMAGE_MAX_MB", 20) << 20, VideoBytes: number("VIDEO_MAX_MB", 50) << 20, MinFree: number("MIN_FREE_DISK_GB", 20) << 30, SMTPHost: os.Getenv("SMTP_HOST"), SMTPPort: Env("SMTP_PORT", "587"), SMTPUser: os.Getenv("SMTP_USER"), SMTPPassword: os.Getenv("SMTP_PASSWORD"), SMTPFrom: os.Getenv("SMTP_FROM")}
	c.PasswordBlocklist = os.Getenv("PASSWORD_BLOCKLIST_FILE")
	c.TemporaryMediaServiceKey = strings.TrimSpace(os.Getenv("TEMPORARY_MEDIA_SERVICE_KEY"))
	c.SMTPSecurity = Env("SMTP_SECURITY", "starttls")
	encodedKey := strings.TrimSpace(os.Getenv("API_KEY_ENCRYPTION_KEY"))
	key, err := base64.StdEncoding.DecodeString(encodedKey)
	if err != nil || len(key) != 32 {
		return c, errors.New("API_KEY_ENCRYPTION_KEY must be configured as base64-encoded 32-byte key material")
	}
	c.APIKeyEncryptionKey = key
	if v := os.Getenv("TRUSTED_PROXIES"); v != "" {
		c.TrustedProxies = strings.Split(v, ",")
	}
	for _, proxy := range c.TrustedProxies {
		if net.ParseIP(strings.TrimSpace(proxy)) == nil {
			if _, _, err := net.ParseCIDR(strings.TrimSpace(proxy)); err != nil {
				return c, errors.New("invalid TRUSTED_PROXIES")
			}
		}
	}
	u, e := url.Parse(c.Origin)
	if e != nil || u.Host == "" || u.Path != "" || u.RawQuery != "" || u.Fragment != "" || u.User != nil {
		return c, errors.New("APP_ORIGIN must be an origin")
	}
	if u.Scheme != "https" && !(c.Development && u.Scheme == "http" && (u.Hostname() == "localhost" || u.Hostname() == "127.0.0.1")) {
		return c, errors.New("HTTPS is required outside localhost development")
	}
	return c, nil
}

func (c Config) String() string { return fmt.Sprintf("%s (%s)", c.Address, c.Driver) }
