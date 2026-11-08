// Package config resolves startup settings once, then passes validated values to the app.
package config

import (
	"encoding/hex"
	"errors"
	"fmt"
	"net"
	"net/mail"
	"net/netip"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"

	"github.com/go-sql-driver/mysql"
	"github.com/go-viper/mapstructure/v2"
	"github.com/redis/go-redis/v9"
	"github.com/spf13/pflag"
	"github.com/spf13/viper"
)

type Config struct {
	Listen, PublicURL, MySQLDSN, RedisURL, RedisPrefix, WebDir string
	AdminName, AdminPassword                                   string
	MasterKey                                                  []byte
	TrustedProxies                                             []string
	SecureCookie                                               bool
	Mail                                                       Mail
	Alipay                                                     Alipay
	Cryptomus                                                  Cryptomus
	Telegram                                                   Telegram
	OperationsEmails                                           []string
	Captcha                                                    Captcha
}

// Secrets are startup settings and are never returned by the HTTP API.
type Mail struct{ Address, Username, Password, From, TLS string }
type Alipay struct{ AppID, PrivateKey, PublicKey, SellerID string }
type Cryptomus struct{ Merchant, Key string }
type Telegram struct{ Token, Username, WebhookSecret string }
type Captcha struct{ SiteKey, Secret string }

// Options selects a single file. An empty File loads an optional .env from the
// working directory. Explicit files must exist. No process environment is mutated.
type Options struct {
	File  string
	Flags *pflag.FlagSet
}

type values struct {
	OperationsEmails      []string `mapstructure:"operations_emails"`
	TurnstileSiteKey      string   `mapstructure:"turnstile_site_key"`
	TurnstileSecret       string   `mapstructure:"turnstile_secret"`
	TelegramToken         string   `mapstructure:"telegram_token"`
	TelegramUsername      string   `mapstructure:"telegram_username"`
	TelegramWebhookSecret string   `mapstructure:"telegram_webhook_secret"`
	SMTPAddress           string   `mapstructure:"smtp_address"`
	SMTPUsername          string   `mapstructure:"smtp_username"`
	SMTPPassword          string   `mapstructure:"smtp_password"`
	SMTPFrom              string   `mapstructure:"smtp_from"`
	SMTPTLS               string   `mapstructure:"smtp_tls"`
	AlipayAppID           string   `mapstructure:"alipay_app_id"`
	AlipayPrivateKey      string   `mapstructure:"alipay_private_key"`
	AlipayPublicKey       string   `mapstructure:"alipay_public_key"`
	AlipaySellerID        string   `mapstructure:"alipay_seller_id"`
	CryptomusMerchant     string   `mapstructure:"cryptomus_merchant"`
	CryptomusKey          string   `mapstructure:"cryptomus_key"`
	Listen                string   `mapstructure:"listen"`
	PublicURL             string   `mapstructure:"public_url"`
	MySQLDSN              string   `mapstructure:"mysql_dsn"`
	RedisURL              string   `mapstructure:"redis_url"`
	RedisPrefix           string   `mapstructure:"redis_prefix"`
	WebDir                string   `mapstructure:"web_dir"`
	AdminName             string   `mapstructure:"admin_name"`
	AdminPassword         string   `mapstructure:"admin_password"`
	MasterKey             string   `mapstructure:"master_key"`
	TrustedProxies        []string `mapstructure:"trusted_proxies"`
}

var defaults = map[string]string{
	"listen": "127.0.0.1:8080", "public_url": "http://127.0.0.1:8080",
	"redis_prefix": "panel-admin", "web_dir": "web/dist", "admin_name": "admin",
}
var keys = []string{"operations_emails", "turnstile_site_key", "turnstile_secret", "listen", "public_url", "mysql_dsn", "redis_url", "redis_prefix", "web_dir", "admin_name", "admin_password", "master_key", "trusted_proxies", "smtp_address", "smtp_username", "smtp_password", "smtp_from", "smtp_tls", "alipay_app_id", "alipay_private_key", "alipay_public_key", "alipay_seller_id", "cryptomus_merchant", "cryptomus_key", "telegram_token", "telegram_username", "telegram_webhook_secret"}

func Load(opts Options) (Config, error) {
	var empty Config
	registry := viper.NewCodecRegistry()
	if err := registry.RegisterCodec("env", literalEnvCodec{}); err != nil {
		return empty, errors.New("configuration decoder unavailable")
	}
	v := viper.NewWithOptions(viper.WithCodecRegistry(registry))
	// Empty required secrets must override files and fail validation, rather than
	// accidentally falling back to a different credential from disk.
	v.AllowEmptyEnv(true)
	for _, key := range keys {
		if err := v.BindEnv(key, "PANEL_"+strings.ToUpper(key)); err != nil {
			return empty, errors.New("configuration environment binding failed")
		}
	}
	for key, value := range defaults {
		v.SetDefault(key, value)
	}
	v.SetDefault("trusted_proxies", []string{})
	if opts.Flags != nil {
		for _, key := range []string{"listen", "public_url", "web_dir"} {
			if flag := opts.Flags.Lookup(strings.ReplaceAll(key, "_", "-")); flag != nil {
				if err := v.BindPFlag(key, flag); err != nil {
					return empty, errors.New("configuration flag binding failed")
				}
			}
		}
	}
	name := opts.File
	if name == "" {
		name = ".env"
	}
	format := "env"
	if strings.EqualFold(filepath.Ext(name), ".yaml") || strings.EqualFold(filepath.Ext(name), ".yml") {
		format = "yaml"
	} else if filepath.Base(name) != ".env" && !strings.EqualFold(filepath.Ext(name), ".env") {
		return empty, errors.New("configuration file must use .env, .yaml or .yml")
	}
	info, err := os.Stat(name)
	if errors.Is(err, os.ErrNotExist) && opts.File == "" {
		// Containers can run entirely from explicitly supplied environment variables.
	} else if err != nil {
		return empty, fmt.Errorf("cannot read configuration file %q", name)
	} else {
		if !info.Mode().IsRegular() || info.Size() > 1<<20 {
			return empty, errors.New("configuration must be a regular file no larger than 1 MiB")
		}
		v.SetConfigFile(name)
		v.SetConfigType(format)
		if err := v.ReadInConfig(); err != nil {
			return empty, fmt.Errorf("cannot parse %s configuration file %q", format, name)
		}
	}
	var raw values
	if err := v.UnmarshalExact(&raw, func(c *mapstructure.DecoderConfig) { c.WeaklyTypedInput = false }); err != nil {
		return empty, errors.New("configuration contains unknown keys or invalid field types")
	}
	// Preserve the former fallback behavior for empty optional string settings.
	if raw.Listen == "" {
		raw.Listen = defaults["listen"]
	}
	if raw.PublicURL == "" {
		raw.PublicURL = defaults["public_url"]
	}
	if raw.RedisPrefix == "" {
		raw.RedisPrefix = defaults["redis_prefix"]
	}
	if raw.WebDir == "" {
		raw.WebDir = defaults["web_dir"]
	}
	if raw.AdminName == "" {
		raw.AdminName = defaults["admin_name"]
	}
	c := Config{Listen: raw.Listen, PublicURL: strings.TrimRight(raw.PublicURL, "/"), MySQLDSN: raw.MySQLDSN, RedisURL: raw.RedisURL, RedisPrefix: raw.RedisPrefix, WebDir: raw.WebDir, AdminName: raw.AdminName, AdminPassword: raw.AdminPassword, TrustedProxies: raw.TrustedProxies}
	c.OperationsEmails = raw.OperationsEmails
	c.Captcha = Captcha{raw.TurnstileSiteKey, raw.TurnstileSecret}
	c.Mail = Mail{raw.SMTPAddress, raw.SMTPUsername, raw.SMTPPassword, raw.SMTPFrom, raw.SMTPTLS}
	c.Alipay = Alipay{raw.AlipayAppID, raw.AlipayPrivateKey, raw.AlipayPublicKey, raw.AlipaySellerID}
	c.Cryptomus = Cryptomus{raw.CryptomusMerchant, raw.CryptomusKey}
	c.Telegram = Telegram{raw.TelegramToken, strings.TrimPrefix(raw.TelegramUsername, "@"), raw.TelegramWebhookSecret}
	c.MasterKey, err = hex.DecodeString(raw.MasterKey)
	if err != nil || len(c.MasterKey) != 32 {
		return empty, errors.New("PANEL_MASTER_KEY / master_key must contain 64 hexadecimal characters; generate it with init-env")
	}
	if err = c.Validate(); err != nil {
		return empty, err
	}
	return c, nil
}

// Validate is shared by service startup and the offline config check command.
func (c *Config) Validate() error {
	_, port, err := net.SplitHostPort(c.Listen)
	n, numberErr := strconv.Atoi(port)
	if err != nil || numberErr != nil || n < 1 || n > 65535 {
		return errors.New("PANEL_LISTEN / listen must be a host:port with a port from 1 to 65535")
	}
	u, err := url.Parse(c.PublicURL)
	if err != nil || u.Host == "" || u.Hostname() == "" || (u.Scheme != "http" && u.Scheme != "https") || u.User != nil || u.Path != "" || u.RawQuery != "" || u.Fragment != "" {
		return errors.New("PANEL_PUBLIC_URL / public_url must be an HTTP(S) origin")
	}
	c.SecureCookie = u.Scheme == "https"
	if len(c.MasterKey) != 32 {
		return errors.New("PANEL_MASTER_KEY / master_key must contain 32 decoded bytes")
	}
	dsn, err := mysql.ParseDSN(c.MySQLDSN)
	if err != nil || dsn.DBName == "" {
		return errors.New("PANEL_MYSQL_DSN / mysql_dsn must be a valid MySQL DSN with a database name")
	}
	if _, err := redis.ParseURL(c.RedisURL); err != nil {
		return errors.New("PANEL_REDIS_URL / redis_url must be a valid redis:// or rediss:// URL")
	}
	if strings.TrimSpace(c.RedisPrefix) == "" || strings.TrimSpace(c.WebDir) == "" {
		return errors.New("redis_prefix and web_dir must not be blank")
	}
	if strings.TrimSpace(c.AdminName) == "" || len(c.AdminName) > 64 {
		return errors.New("administrator name must contain 1–64 bytes")
	}
	if c.AdminPassword != "" && (len(c.AdminPassword) < 12 || len(c.AdminPassword) > 72) {
		return errors.New("initial administrator password must contain 12–72 bytes when provided")
	}
	if c.Mail.Address != "" {
		if _, _, err := net.SplitHostPort(c.Mail.Address); err != nil {
			return errors.New("smtp_address must be host:port")
		}
		_, fromErr := mail.ParseAddress(c.Mail.From)
		if fromErr != nil || strings.ContainsAny(c.Mail.From+c.Mail.Username, "\r\n") {
			return errors.New("smtp_from is required and mail headers must be single-line")
		}
		if c.Mail.Username == "" && c.Mail.Password != "" {
			return errors.New("smtp_username is required when a password is set")
		}
		if c.Mail.TLS == "" {
			c.Mail.TLS = "starttls"
		}
		if c.Mail.TLS != "starttls" && c.Mail.TLS != "tls" {
			return errors.New("smtp_tls must be starttls or tls")
		}
	} else if c.Mail.From+c.Mail.Username+c.Mail.Password+c.Mail.TLS != "" {
		return errors.New("smtp_address is required")
	}
	if (c.Alipay.AppID+c.Alipay.PrivateKey+c.Alipay.PublicKey+c.Alipay.SellerID != "") && (c.Alipay.AppID == "" || c.Alipay.PrivateKey == "" || c.Alipay.PublicKey == "" || c.Alipay.SellerID == "") {
		return errors.New("all four alipay settings are required")
	}
	if (c.Cryptomus.Merchant == "") != (c.Cryptomus.Key == "") {
		return errors.New("cryptomus merchant and payment key are both required")
	}
	if c.Telegram.Token+c.Telegram.Username+c.Telegram.WebhookSecret != "" {
		botID, botIDErr := strconv.ParseUint(strings.SplitN(c.Telegram.Token, ":", 2)[0], 10, 52)
		if botIDErr != nil || botID == 0 || !regexp.MustCompile(`^[0-9]{1,20}:[A-Za-z0-9_-]{20,200}$`).MatchString(c.Telegram.Token) || !regexp.MustCompile(`^[A-Za-z0-9_]{5,32}$`).MatchString(c.Telegram.Username) || !regexp.MustCompile(`^[A-Za-z0-9_-]{32,256}$`).MatchString(c.Telegram.WebhookSecret) {
			return errors.New("telegram_token, telegram_username and a 32–256 character telegram_webhook_secret are required")
		}
	}
	if len(c.OperationsEmails) > 10 {
		return errors.New("operations_emails supports at most 10 addresses")
	}
	for i, value := range c.OperationsEmails {
		address, e := mail.ParseAddress(value)
		if e != nil || address.Address != value || strings.ContainsAny(value, "\r\n") {
			return errors.New("operations_emails must contain plain email addresses")
		}
		c.OperationsEmails[i] = strings.ToLower(value)
	}
	if (c.Captcha.SiteKey == "") != (c.Captcha.Secret == "") {
		return errors.New("turnstile_site_key and turnstile_secret are both required")
	}
	if len(c.Captcha.SiteKey) > 200 || len(c.Captcha.Secret) > 200 || strings.ContainsAny(c.Captcha.SiteKey+c.Captcha.Secret, "\r\n") {
		return errors.New("invalid Turnstile configuration")
	}
	proxies := make([]string, 0, len(c.TrustedProxies))
	for _, value := range c.TrustedProxies {
		value = strings.TrimSpace(value)
		if value == "" {
			continue
		}
		if _, err := netip.ParseAddr(value); err != nil {
			if _, err = netip.ParsePrefix(value); err != nil {
				return errors.New("trusted_proxies must contain only IP addresses or CIDRs")
			}
		}
		proxies = append(proxies, value)
	}
	c.TrustedProxies = proxies
	return nil
}
