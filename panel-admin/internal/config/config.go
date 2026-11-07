package config

import (
	"bufio"
	"encoding/hex"
	"errors"
	"net/url"
	"os"
	"strconv"
	"strings"
)

type Config struct {
	Listen, PublicURL, MySQLDSN, RedisURL, RedisPrefix, WebDir string
	AdminName, AdminPassword                                   string
	MasterKey                                                  []byte
	TrustedProxies                                             []string
	SecureCookie                                               bool
}

// LoadEnv accepts simple KEY=value or quoted values without executing shell
// expressions. Existing process variables always take precedence.
func LoadEnv(path string) error {
	f, err := os.Open(path)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	defer f.Close()
	s := bufio.NewScanner(f)
	for s.Scan() {
		line := strings.TrimSpace(s.Text())
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		key, value, ok := strings.Cut(line, "=")
		if !ok {
			return errors.New("invalid environment file")
		}
		key = strings.TrimSpace(key)
		value = strings.TrimSpace(value)
		if strings.HasPrefix(value, "\"") {
			var err error
			value, err = strconv.Unquote(value)
			if err != nil {
				return errors.New("invalid quoted environment value")
			}
		}
		if _, exists := os.LookupEnv(key); !exists {
			if err := os.Setenv(key, value); err != nil {
				return err
			}
		}
	}
	return s.Err()
}

func Load() (Config, error) {
	get := func(key, fallback string) string {
		if v := os.Getenv(key); v != "" {
			return v
		}
		return fallback
	}
	c := Config{Listen: get("PANEL_LISTEN", "127.0.0.1:8080"), PublicURL: strings.TrimRight(get("PANEL_PUBLIC_URL", "http://127.0.0.1:8080"), "/"), MySQLDSN: os.Getenv("PANEL_MYSQL_DSN"), RedisURL: os.Getenv("PANEL_REDIS_URL"), RedisPrefix: get("PANEL_REDIS_PREFIX", "panel-admin"), WebDir: get("PANEL_WEB_DIR", "web/dist"), AdminName: get("PANEL_ADMIN_NAME", "admin"), AdminPassword: os.Getenv("PANEL_ADMIN_PASSWORD")}
	u, err := url.Parse(c.PublicURL)
	if err != nil || u.Host == "" || (u.Scheme != "http" && u.Scheme != "https") || u.User != nil || u.Path != "" || u.RawQuery != "" || u.Fragment != "" {
		return c, errors.New("PANEL_PUBLIC_URL must be an HTTP(S) origin")
	}
	c.SecureCookie = u.Scheme == "https"
	c.MasterKey, err = hex.DecodeString(os.Getenv("PANEL_MASTER_KEY"))
	if err != nil || len(c.MasterKey) != 32 {
		return c, errors.New("PANEL_MASTER_KEY must contain 64 hexadecimal characters; generate it with init-env")
	}
	if c.MySQLDSN == "" || c.RedisURL == "" {
		return c, errors.New("PANEL_MYSQL_DSN and PANEL_REDIS_URL are required")
	}
	if len(c.AdminName) > 64 {
		return c, errors.New("administrator name is too long")
	}
	for _, p := range strings.Split(os.Getenv("PANEL_TRUSTED_PROXIES"), ",") {
		if p = strings.TrimSpace(p); p != "" {
			c.TrustedProxies = append(c.TrustedProxies, p)
		}
	}
	return c, nil
}
