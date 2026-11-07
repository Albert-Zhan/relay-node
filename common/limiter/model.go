package limiter

import "errors"

type GlobalDeviceLimitConfig struct {
	Namespace       string `mapstructure:"Namespace"`
	FailClosed      bool   `mapstructure:"FailClosed"`
	LeaseLossPolicy string `mapstructure:"LeaseLossPolicy"` // allow (default) or disconnect after a verified denial
	LeaseLossGrace  int    `mapstructure:"LeaseLossGrace"`  // seconds after the first verified renewal denial
	Enable          bool   `mapstructure:"Enable"`
	RedisNetwork    string `mapstructure:"RedisNetwork"` // tcp or unix
	RedisAddr       string `mapstructure:"RedisAddr"`    // host:port, or /path/to/unix.sock
	RedisUsername   string `mapstructure:"RedisUsername"`
	RedisPassword   string `mapstructure:"RedisPassword"`
	RedisDB         int    `mapstructure:"RedisDB"`
	Timeout         int    `mapstructure:"Timeout"`
	Expiry          int    `mapstructure:"Expiry"` // second
}

func (c *GlobalDeviceLimitConfig) Validate() error {
	if c == nil || !c.Enable {
		return nil
	}
	if c.RedisAddr == "" || c.Timeout <= 0 || c.Expiry < 3 {
		return errors.New("global device limit requires RedisAddr, Timeout > 0, Expiry >= 3")
	}
	if c.LeaseLossPolicy != "" && c.LeaseLossPolicy != "allow" && c.LeaseLossPolicy != "disconnect" {
		return errors.New("LeaseLossPolicy must be allow or disconnect")
	}
	if c.LeaseLossGrace < 0 {
		return errors.New("LeaseLossGrace cannot be negative")
	}
	return nil
}
