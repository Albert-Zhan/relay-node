package controller

import (
	"github.com/Albert-Zhan/relay-node/common/limiter"
	"github.com/Albert-Zhan/relay-node/common/mylego"
)

type Config struct {
	AllowPrivateIP          bool                             `mapstructure:"AllowPrivateIP"`
	ListenIP                string                           `mapstructure:"ListenIP"`
	SendIP                  string                           `mapstructure:"SendIP"`
	UpdatePeriodic          int                              `mapstructure:"UpdatePeriodic"`
	CertConfig              *mylego.CertConfig               `mapstructure:"CertConfig"`
	DNSType                 string                           `mapstructure:"DNSType"`
	DisableUploadTraffic    bool                             `mapstructure:"DisableUploadTraffic"`
	DisableGetRule          bool                             `mapstructure:"DisableGetRule"`
	EnableProxyProtocol     bool                             `mapstructure:"EnableProxyProtocol"`
	EnableFallback          bool                             `mapstructure:"EnableFallback"`
	DisableSniffing         bool                             `mapstructure:"DisableSniffing"`
	GlobalDeviceLimitConfig *limiter.GlobalDeviceLimitConfig `mapstructure:"GlobalDeviceLimitConfig"`
	FallBackConfigs         []*FallBackConfig                `mapstructure:"FallBackConfigs"`
}

type FallBackConfig struct {
	SNI              string `mapstructure:"SNI"`
	Alpn             string `mapstructure:"Alpn"`
	Path             string `mapstructure:"Path"`
	Dest             string `mapstructure:"Dest"`
	ProxyProtocolVer uint64 `mapstructure:"ProxyProtocolVer"`
}
