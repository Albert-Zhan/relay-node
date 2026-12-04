package egress

import (
	"encoding/json/v2"
	"errors"
	"fmt"
	"slices"

	"github.com/xtls/xray-core/app/router"
	"github.com/xtls/xray-core/infra/conf"
)

type routerConfig = router.Config

func (m *Manager) buildRules(all map[string]binding) (*router.Config, error) {
	if len(all) == 0 {
		return m.base.Build()
	}
	keys := make([]string, 0, len(all))
	for key := range all {
		keys = append(keys, key)
	}
	slices.Sort(keys)
	rules := []map[string]any{}
	for _, key := range keys {
		b := all[key]
		if !b.allowPrivate {
			rules = append(rules, map[string]any{"type": "field", "inboundTag": []string{b.inbound}, "ip": []string{"0.0.0.0/8", "10.0.0.0/8", "100.64.0.0/10", "127.0.0.0/8", "169.254.0.0/16", "172.16.0.0/12", "192.168.0.0/16", "224.0.0.0/4", "240.0.0.0/4", "::/128", "::1/128", "fc00::/7", "fe80::/10", "ff00::/8"}, "outboundTag": b.block})
		}
		for i, r := range b.config.Rules {
			rule := map[string]any{"type": "field", "inboundTag": []string{b.inbound}, "network": r.Network, "outboundTag": b.tags[r.OutboundID], "ruleTag": fmt.Sprintf("%s-rule-%d", b.block, i)}
			if r.Port != "" {
				rule["port"] = r.Port
			}
			switch r.MatchType {
			case "domain":
				rule["domain"] = []string{"full:" + r.Value}
			case "domain_suffix":
				rule["domain"] = []string{"domain:" + r.Value}
			case "geosite":
				rule["domain"] = []string{"ext:" + b.asset + ":" + r.Value}
			case "geoip":
				rule["ip"] = []string{"ext:" + b.geoIP + ":" + r.Value}
			case "ip", "cidr":
				rule["ip"] = []string{r.Value}
			}
			rules = append(rules, rule)
		}
		rules = append(rules, map[string]any{"type": "field", "inboundTag": []string{b.inbound}, "network": "tcp,udp", "outboundTag": b.tags[b.config.DefaultOutboundID]})
	}
	raw, e := json.Marshal(map[string]any{"domainStrategy": "AsIs", "rules": rules})
	if e != nil {
		return nil, e
	}
	var config conf.RouterConfig
	if json.Unmarshal(raw, &config) != nil {
		return nil, errors.New("cannot compile routing rules")
	}
	compiled, e := config.Build()
	if e != nil {
		return nil, errors.New("routing rules or geosite category rejected by core")
	}
	// Local rules are allowed only when no managed policy is enabled. They remain
	// intact for restoration when the final managed binding is removed.
	return compiled, nil
}
