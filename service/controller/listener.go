package controller

import (
	"crypto/sha256"
	"fmt"

	"github.com/Albert-Zhan/relay-node/api"
	"github.com/Albert-Zhan/relay-node/app/mydispatcher"
)

// Keep raw hosts, credentials and the accounting delimiter out of core tags.
func (c *Controller) nodeTag() string {
	id := sha256.Sum256([]byte(c.Identity()))
	return fmt.Sprintf("relay-node-%x", id[:16])
}

func listenAddress(cfg *Config, node *api.NodeInfo) string {
	if node.ListenIP != "" {
		return node.ListenIP
	}
	if node.ListenIPv6 != "" {
		return node.ListenIPv6
	}
	return cfg.ListenIP
}

func (c *Controller) listener(node *api.NodeInfo) mydispatcher.Listener {
	return mydispatcher.Listener{
		Address: listenAddress(c.config, node), Port: node.Port,
		TCP: node.NodeType != "Hysteria2",
		UDP: node.NodeType == "Hysteria2" || node.NodeType == "Shadowsocks" && !node.DisableUDP,
	}
}

func (c *Controller) listeners(node *api.NodeInfo) []mydispatcher.Listener {
	first := c.listener(node)
	if node.ListenIP == "" || node.ListenIPv6 == "" {
		return []mydispatcher.Listener{first}
	}
	second := first
	second.Address = node.ListenIPv6
	return []mydispatcher.Listener{first, second}
}

// ReserveListener validates the same sockets in preflight and during startup.
func (c *Controller) ReserveListener() error {
	return c.dispatcher.ClaimListeners(c.Tag, c.listeners(c.nodeInfo)...)
}

func (c *Controller) keepCurrentListener() {
	if !c.nodeDirty && len(c.cleanupPlans) == 0 {
		c.dispatcher.KeepListeners(c.Tag, c.listeners(c.nodeInfo)...)
	}
}
