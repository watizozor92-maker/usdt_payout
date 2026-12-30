package config

import (
	"errors"
	"fmt"
	"net/url"
	"os"
	"strconv"
	"strings"
	"time"
	"usdt_payout/internal/amount"
)

type Config struct {
	Paused                                                       bool
	CallbackURL                                                  string
	Limits                                                       [3]int64
	HTTPAddr, DBPath, AppID, AppSecret, CallbackKey              string
	CallbackAllowedHosts                                         []string
	Driver, TronAPIURL, TronAPIKey, TronPrivateKey, TronContract string
	TronConfirmations, Workers, MaxAttempts, CallbackMaxAttempts int
	TronConfirmTimeout                                           time.Duration
}

func Load() (Config, error) {
	c := Config{
		Paused:   os.Getenv("PAYOUT_PAUSED") != "false",
		HTTPAddr: env("HTTP_ADDR", ":8088"), DBPath: env("DB_PATH", "./data/payout.db"),
		AppID: os.Getenv("APP_ID"), AppSecret: os.Getenv("APP_SECRET"), CallbackKey: os.Getenv("CALLBACK_KEY"),
		Driver: env("PAYOUT_DRIVER", "tron"), TronAPIURL: strings.TrimRight(env("TRON_API_URL", "https://api.trongrid.io"), "/"),
		TronAPIKey: os.Getenv("TRON_API_KEY"), TronPrivateKey: strings.TrimPrefix(os.Getenv("TRON_PRIVATE_KEY"), "0x"),
		TronContract:      env("TRON_USDT_CONTRACT", "TR7NHqjeKQxGTCi8q8ZY4pL8otSzgjLj6t"),
		TronConfirmations: envInt("TRON_CONFIRMATIONS", 20), Workers: envInt("WORKERS", 1),
		MaxAttempts: envInt("MAX_ATTEMPTS", 8), CallbackMaxAttempts: envInt("CALLBACK_MAX_ATTEMPTS", 20),
		TronConfirmTimeout: 10 * time.Minute,
	}
	if v := os.Getenv("TRON_CONFIRM_TIMEOUT"); v != "" {
		d, err := time.ParseDuration(v)
		if err != nil {
			return c, fmt.Errorf("invalid TRON_CONFIRM_TIMEOUT: %w", err)
		}
		c.TronConfirmTimeout = d
	}
	for _, h := range strings.Split(os.Getenv("CALLBACK_ALLOWED_HOSTS"), ",") {
		if h = strings.TrimSpace(strings.ToLower(h)); h != "" {
			c.CallbackAllowedHosts = append(c.CallbackAllowedHosts, h)
		}
	}
	if c.AppID == "" {
		return c, errors.New("APP_ID is required")
	}
	if len(c.AppSecret) < 32 {
		return c, errors.New("APP_SECRET must contain at least 32 characters")
	}
	if c.Paused {
		return c, nil
	}
	// The game uses a fixed compatibility marker. HMAC authentication uses AppSecret.
	if strings.TrimSpace(c.CallbackKey) == "" || strings.ContainsAny(c.CallbackKey, "&=\r\n") || c.CallbackKey == c.AppSecret {
		return c, errors.New("invalid CALLBACK_KEY; keep it separate from APP_SECRET")
	}
	for i, k := range []string{"MAX_USDT_PER_ORDER", "MAX_USDT_PER_MINUTE", "MAX_USDT_PER_DAY"} {
		v, _, err := amount.ParseUSDT(os.Getenv(k))
		if err != nil {
			return c, fmt.Errorf("invalid %s", k)
		}
		c.Limits[i] = v
	}
	c.CallbackURL = os.Getenv("CALLBACK_URL")
	u, err := url.Parse(c.CallbackURL)
	if err != nil || u.Scheme != "https" || u.Hostname() == "" || u.User != nil || u.Port() != "" || u.Path == "" || u.RawQuery != "" || u.Fragment != "" || strings.ContainsAny(c.CallbackURL, "&=") {
		return c, errors.New("fixed HTTPS CALLBACK_URL required")
	}
	if c.TronAPIURL != "https://api.trongrid.io" || c.TronContract != "TR7NHqjeKQxGTCi8q8ZY4pL8otSzgjLj6t" || c.TronConfirmations < 20 || c.MaxAttempts < 1 || c.TronConfirmTimeout <= 0 {
		return c, errors.New("invalid mainnet settings")
	}
	if c.Workers < 1 || c.Workers > 16 {
		return c, errors.New("WORKERS must be between 1 and 16")
	}
	if c.Driver != "tron" && c.Driver != "mock" {
		return c, errors.New("PAYOUT_DRIVER must be tron or mock")
	}
	if c.Driver == "tron" && len(c.TronPrivateKey) != 64 {
		return c, errors.New("TRON_PRIVATE_KEY must be a 32-byte hex private key")
	}
	if c.Driver == "tron" && len(c.CallbackAllowedHosts) == 0 {
		return c, errors.New("CALLBACK_ALLOWED_HOSTS is required when PAYOUT_DRIVER=tron")
	}
	return c, nil
}

func env(k, d string) string {
	if v := os.Getenv(k); v != "" {
		return v
	}
	return d
}
func envInt(k string, d int) int {
	v, e := strconv.Atoi(os.Getenv(k))
	if e == nil {
		return v
	}
	return d
}
