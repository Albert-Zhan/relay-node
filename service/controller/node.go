package controller

import (
	"errors"
	"fmt"
	"slices"

	"github.com/Albert-Zhan/relay-node/api"
	"github.com/Albert-Zhan/relay-node/common/egress"
	"github.com/xtls/xray-core/common/protocol"
	"github.com/xtls/xray-core/core"
)

type handlerPlan struct {
	certificate *api.CertificateStatus
	in          *core.InboundHandlerConfig
	in6         *core.InboundHandlerConfig
	out         *core.OutboundHandlerConfig
}

func (c *Controller) prepareNode(node *api.NodeInfo, tag string) (*handlerPlan, error) {
	return c.prepareNodeMode(node, tag, false)
}
func (c *Controller) prepareNodeLocked(node *api.NodeInfo, tag string) (*handlerPlan, error) {
	return c.prepareNodeMode(node, tag, true)
}
func (c *Controller) prepareNodeMode(node *api.NodeInfo, tag string, locked bool) (*handlerPlan, error) {
	config, certificate, err := c.certificateConfig(node, locked)
	if err != nil {
		return nil, err
	}
	build := func(info *api.NodeInfo) (*core.InboundHandlerConfig, error) {
		fn := func() (*core.InboundHandlerConfig, error) { return InboundBuilder(config, info, tag) }
		if locked {
			return withoutStateLock(c, fn)
		}
		return fn()
	}
	in, err := build(node)
	if err != nil {
		return nil, err
	}
	var in6 *core.InboundHandlerConfig
	if node.ListenIP != "" && node.ListenIPv6 != "" {
		secondary := *node
		secondary.ListenIP = ""
		in6, err = build(&secondary)
		if err != nil {
			return nil, err
		}
	}
	out, err := OutboundBuilder(config, node, tag)
	if err != nil {
		return nil, err
	}
	return &handlerPlan{in: in, in6: in6, out: out, certificate: certificate}, nil
}

func (c *Controller) stageCertificate(plan *handlerPlan) {
	if plan.certificate != nil {
		status := *plan.certificate
		c.pendingCertificateStatus = &status
	}
}

func (c *Controller) installNode(node *api.NodeInfo, users *[]api.UserInfo, tag string, plan *handlerPlan) error {
	if plan == nil {
		return errors.New("missing prepared listener")
	}
	if c.dispatcher.Limiter.HasInbound(tag) {
		return fmt.Errorf("duplicate node listener tag: %s", tag)
	}
	if err := c.dispatcher.Limiter.AddInboundLimiter(tag, node.SpeedLimit, users, c.config.GlobalDeviceLimitConfig); err != nil {
		return err
	}
	keys := make([]string, 0, len(*users))
	for _, u := range *users {
		keys = append(keys, c.buildUserTag(&u))
	}
	if err := c.dispatcher.SetUserAccess(tag, keys); err != nil {
		return errors.Join(err, c.dispatcher.Limiter.DeleteInboundLimiter(tag))
	}
	c.dispatcher.SetNodeScope(tag, c.clientInfo.APIHost)
	c.dispatcher.OpenInbound(tag)
	var installed handlerPlan
	rollback := func(cause error) error {
		closeErr := c.dispatcher.CloseInbound(tag)
		removeErr := c.uninstallNode(&installed)
		if removeErr != nil {
			c.cleanupPlans = append(c.cleanupPlans, installed)
		}
		return errors.Join(cause, closeErr, removeErr, c.dispatcher.Limiter.DeleteInboundLimiter(tag))
	}
	if err := c.addOutbound(plan.out); err != nil {
		return rollback(err)
	}
	installed.out = plan.out
	if c.routingConfig != nil && c.dispatcher.Egress != nil {
		if err := c.dispatcher.Egress.Apply(c.ctx, c.Identity(), tag, *c.routingConfig, c.config.AllowPrivateIP); err != nil {
			return rollback(&routingActivationError{err})
		}
	}
	if err := c.addInboundSet(plan.in, plan.in6); err != nil {
		return rollback(err)
	}
	installed.in = plan.in
	if err := c.addNewUser(users, node); err != nil {
		return rollback(c.userApplyFailure(err))
	}
	for i, u := range *users {
		c.trafficUsers[keys[i]] = u
	}
	c.stageCertificate(plan)
	if c.routingConfig != nil {
		c.appliedRoutingRevision = c.routingConfig.Revision()
	}
	return nil
}

func (c *Controller) uninstallNode(plan *handlerPlan) error {
	if plan == nil {
		return nil
	}
	var err error
	if plan.in != nil {
		err = errors.Join(c.dispatcher.CloseInbound(plan.in.Tag), c.removeInbound(plan.in.Tag))
	}
	if plan.out != nil {
		err = errors.Join(err, c.removeOutbound(plan.out.Tag))
	}
	return err
}

// Failed additions can leave individual handlers behind even when no complete
// plan was installed. Retry every partial cleanup before restoring the snapshot.
func (c *Controller) cleanupHandlers() error {
	var err error
	for i := range c.cleanupPlans {
		err = errors.Join(err, c.uninstallNode(&c.cleanupPlans[i]))
	}
	return errors.Join(err, c.uninstallNode(c.plan))
}

// restoreNode repairs a partially dismantled node from validated cached state.
// It runs before panel requests, so recovery does not depend on panel uptime.
func (c *Controller) restoreNode() error {
	c.nodeDirty = true
	err := errors.Join(c.cleanupHandlers(), c.dispatcher.Limiter.DeleteInboundLimiter(c.Tag))
	if err != nil {
		return fmt.Errorf("clean up node before recovery: %w", err)
	}
	c.cleanupPlans = nil
	if err := c.installNode(c.nodeInfo, c.userList, c.Tag, c.plan); err != nil {
		return fmt.Errorf("restore cached node: %w", err)
	}
	if err := c.dispatcher.RuleManager.UpdateRule(c.Tag, c.rules); err != nil {
		return fmt.Errorf("restore cached rules: %w", err)
	}
	c.nodeDirty = false
	return nil
}

// If adding a new credential fails, apply removals even after the core rolls
// back the attempted update. A failed core rollback requires a fresh start.
func (c *Controller) syncAuthorizedUsers(users *[]api.UserInfo) error {
	if err := c.syncUsers(users); err != nil {
		c.usersError = "users_apply_failed"
		if c.nodeDirty {
			return errors.Join(err, c.suspendNode())
		}
		return errors.Join(err, c.restrictRollbackUsers(users))
	}
	return nil
}

// Keep only the intersection of the old and new credential generations on
// the running listener. New credentials belong to the candidate configuration.
// Even a failed bind must roll back to this restricted set.
func (c *Controller) restrictRollbackUsers(users *[]api.UserInfo) error {
	if c.userList == users || slices.Equal(*c.userList, *users) {
		return nil
	}
	next := make(map[int]*api.UserInfo, len(*users))
	for i := range *users {
		u := &(*users)[i]
		next[u.UID] = u
	}
	kept := make([]api.UserInfo, 0, min(len(*users), len(*c.userList)))
	for _, old := range *c.userList {
		if u := next[old.UID]; u != nil && sameUserCredentials(old, *u) {
			kept = append(kept, *u)
		}
	}
	if slices.Equal(*c.userList, kept) {
		return nil
	}
	// Preserve the last fully acknowledged revision until the whole update succeeds.
	if err := c.syncUsers(&kept); err != nil {
		// A partial core update cannot safely serve the former snapshot.
		return errors.Join(c.userApplyFailure(err), c.suspendNode())
	}
	return nil
}

func (c *Controller) replaceNode(node *api.NodeInfo, users *[]api.UserInfo, plan *handlerPlan) error {
	if err := c.dispatcher.ClaimListeners(c.Tag, c.listeners(node)...); err != nil {
		return err
	}
	defer c.keepCurrentListener()
	if err := checkTunnelAddresses(c.nodeInfo, node); err != nil {
		return err
	}
	// Certificate rotation already prepared the exact plan being compared.
	if plan == nil {
		var err error
		plan, err = c.prepareNodeLocked(node, c.Tag)
		if err != nil {
			return err
		}
	}
	if err := c.validateUsers(users, node); err != nil {
		return c.userApplyFailure(err)
	}
	c.collectTraffic()
	oldNode, oldUsers, oldPlan := c.nodeInfo, c.userList, c.plan
	c.nodeDirty = true
	if err := c.uninstallNode(oldPlan); err != nil {
		return errors.Join(fmt.Errorf("remove previous node: %w", err), c.restoreNode())
	}
	if err := c.dispatcher.Limiter.DeleteInboundLimiter(c.Tag); err != nil {
		return errors.Join(err, c.restoreNode())
	}
	c.nodeInfo, c.userList = node, users
	if err := c.installNode(node, users, c.Tag, plan); err != nil {
		c.nodeInfo, c.userList, c.plan = oldNode, oldUsers, oldPlan
		return errors.Join(fmt.Errorf("replace node: %w", err), c.restoreNode())
	}
	c.plan = plan
	if err := c.dispatcher.RuleManager.UpdateRule(c.Tag, c.rules); err != nil {
		return err
	}
	c.nodeDirty = false
	return nil
}

func sameUserCredentials(a, b api.UserInfo) bool {
	return a.UID == b.UID && a.UUID == b.UUID && a.Passwd == b.Passwd
}

func compareUserList(old, next *[]api.UserInfo) (deleted, added, limits []api.UserInfo) {
	// Panels without ETags may return the same full list on every poll.
	if old == next || slices.Equal(*old, *next) {
		return nil, nil, nil
	}
	// Inputs have unique UIDs. Remove matches from one index, preserving
	// original removal order and panel insertion order even on rotation.
	remaining := make(map[int]int, len(*next))
	for i, u := range *next {
		remaining[u.UID] = i
	}
	for _, u := range *old {
		i, ok := remaining[u.UID]
		if !ok || !sameUserCredentials(u, (*next)[i]) {
			deleted = append(deleted, u)
			continue
		}
		delete(remaining, u.UID)
		if v := (*next)[i]; u != v {
			limits = append(limits, v)
		}
	}
	if len(remaining) > 0 {
		for _, u := range *next {
			if _, ok := remaining[u.UID]; ok {
				added = append(added, u)
			}
		}
	}
	return
}

func (c *Controller) syncUsers(users *[]api.UserInfo) error {
	deleted, added, limits := compareUserList(c.userList, users)
	if len(deleted)+len(added)+len(limits) == 0 {
		return nil
	}
	if len(added) > 0 {
		candidates := &added
		if c.nodeInfo.NodeType == "Hysteria2" || c.nodeInfo.NodeType == "AnyTLS" {
			candidates = users
		}
		if err := c.validateUsers(candidates, c.nodeInfo); err != nil {
			return err
		}
	}
	c.collectTraffic()
	var removed, installed []api.UserInfo
	rollback := func(cause error) error {
		var errs []error
		for _, u := range installed {
			errs = append(errs, c.removeUsers([]string{c.buildUserTag(&u)}, c.Tag))
		}
		for _, u := range removed {
			one := []api.UserInfo{u}
			errs = append(errs, c.addNewUser(&one, c.nodeInfo))
		}
		restoreErr := errors.Join(errs...)
		if restoreErr != nil {
			// The cached list no longer describes the core. Repair it before
			// fetching panel state, including when the panel answers 304.
			c.nodeDirty = true
		}
		return errors.Join(cause, restoreErr)
	}
	for _, u := range deleted {
		if err := c.removeUsers([]string{c.buildUserTag(&u)}, c.Tag); err != nil {
			return rollback(err)
		}
		removed = append(removed, u)
	}
	for _, u := range added {
		one := []api.UserInfo{u}
		if err := c.addNewUser(&one, c.nodeInfo); err != nil {
			return rollback(err)
		}
		installed = append(installed, u)
	}
	keys := make([]string, 0, len(deleted))
	for _, u := range deleted {
		keys = append(keys, c.buildUserTag(&u))
	}
	c.dispatcher.Limiter.RemoveUsers(c.Tag, keys)
	changed := append(added, limits...)
	if err := c.dispatcher.Limiter.UpdateInboundLimiter(c.Tag, &changed); err != nil {
		// Core rollback alone cannot restore removed limiter accounts.
		c.nodeDirty = true
		return rollback(err)
	}
	for _, u := range changed {
		c.trafficUsers[c.buildUserTag(&u)] = u
	}
	if len(deleted)+len(added) > 0 {
		nextKeys := make([]string, 0, len(*users))
		for _, u := range *users {
			nextKeys = append(nextKeys, c.buildUserTag(&u))
		}
		if err := c.dispatcher.SetUserAccess(c.Tag, nextKeys); err != nil {
			c.nodeDirty = true
			return rollback(err)
		}
	}
	c.userList = users
	c.logger.Printf("%d users removed, %d users added, %d limits updated", len(deleted), len(added), len(limits))
	return nil
}

func (c *Controller) validateUsers(users *[]api.UserInfo, node *api.NodeInfo) error {
	if node.NodeType == "AnyTLS" {
		return validateAnyTLSUsers(*users)
	}
	oldNode := c.nodeInfo
	c.nodeInfo = node
	defer func() { c.nodeInfo = oldNode }()
	built, err := c.protocolUsers(users, node)
	if err != nil {
		return err
	}
	for i, u := range built {
		if u == nil {
			return fmt.Errorf("invalid account for user %d", (*users)[i].UID)
		}
		if _, err := u.ToMemoryUser(); err != nil {
			return accountError((*users)[i].UID, "validate", err)
		}
	}
	return nil
}

func (c *Controller) protocolUsers(users *[]api.UserInfo, node *api.NodeInfo) ([]*protocol.User, error) {
	switch node.NodeType {
	case "AnyTLS":
		return c.buildAnyTLSUsers(*users), nil
	case "Vless":
		return c.buildVlessUser(users), nil
	case "Vmess":
		return c.buildVmessUser(users), nil
	case "Trojan":
		return c.buildTrojanUser(users), nil
	case "Hysteria2":
		return c.buildHysteria2Users(*users)
	case "Shadowsocks":
		return c.buildSSUser(users), nil
	default:
		return nil, fmt.Errorf("unsupported node type: %s", node.NodeType)
	}
}

// Snapshot holds already validated state for rollback without requiring a
// working panel connection after a configuration switch fails.
type Snapshot struct {
	waitingRouting         bool
	routingError           string
	routingConfig          *egress.Config
	appliedRoutingRevision string
	appliedRulesRevision   string
	appliedUsersRevision   string
	client                 api.API
	config                 *Config
	node                   *api.NodeInfo
	users                  []api.UserInfo
	plan                   *handlerPlan
	rules                  []api.DetectRule
	suspended              bool
	waitingCertificate     bool
}

func (c *Controller) Snapshot() Snapshot {
	c.mu.Lock()
	defer c.mu.Unlock()
	return Snapshot{waitingRouting: c.waitingRouting, routingError: c.routingError, routingConfig: c.routingConfig, appliedRoutingRevision: c.appliedRoutingRevision, client: c.apiClient, config: c.config, appliedRulesRevision: c.appliedRulesRevision, appliedUsersRevision: c.appliedUsersRevision,
		node: c.nodeInfo, users: append([]api.UserInfo{}, (*c.userList)...),
		plan: c.plan, rules: append([]api.DetectRule{}, c.rules...), suspended: c.suspended, waitingCertificate: c.waitingCertificate}
}

func Restore(server *core.Instance, s Snapshot) *Controller {
	c := New(server, s.client, s.config)
	// Force the first post-rollback poll to reconcile against the panel.
	// The client can hold ETags from a partially completed synchronization.
	if client, ok := s.client.(api.CacheInvalidator); ok {
		client.InvalidateCache()
	}
	c.waitingRouting, c.routingError = s.waitingRouting, s.routingError
	c.routingConfig, c.appliedRoutingRevision = s.routingConfig, s.appliedRoutingRevision
	c.nodeInfo, c.userList, c.plan, c.rules = s.node, &s.users, s.plan, s.rules
	c.appliedRulesRevision = s.appliedRulesRevision
	c.appliedUsersRevision = s.appliedUsersRevision
	c.suspended = s.suspended
	c.waitingCertificate = s.waitingCertificate
	c.Tag = c.nodeTag()
	c.prepared = true
	return c
}

// A business rejection must stop serving cached credentials. Network failures
// retain the running node and never call this path.
func (c *Controller) suspendNode() error {
	c.suspended = true
	err := errors.Join(c.cleanupHandlers(), c.dispatcher.Limiter.DeleteInboundLimiter(c.Tag))
	c.collectTraffic()
	c.nodeDirty = err != nil
	if err == nil {
		c.cleanupPlans = nil
	}
	return err
}

func (c *Controller) resumeNode(node *api.NodeInfo, users *[]api.UserInfo) error {
	if err := c.dispatcher.ClaimListeners(c.Tag, c.listeners(node)...); err != nil {
		return err
	}
	defer c.keepCurrentListener()
	plan, err := c.prepareNodeLocked(node, c.Tag)
	if err != nil {
		return err
	}
	if err := c.validateUsers(users, node); err != nil {
		return c.userApplyFailure(err)
	}
	oldNode, oldUsers, oldPlan := c.nodeInfo, c.userList, c.plan
	c.nodeInfo, c.userList, c.plan = node, users, plan
	err = c.installNode(node, users, c.Tag, plan)
	if err == nil {
		err = c.dispatcher.RuleManager.UpdateRule(c.Tag, c.rules)
	}
	if err != nil {
		cleanupErr := c.suspendNode()
		if cleanupErr != nil {
			c.cleanupPlans = append(c.cleanupPlans, *plan)
		}
		c.nodeInfo, c.userList, c.plan = oldNode, oldUsers, oldPlan
		return errors.Join(err, cleanupErr)
	}
	c.suspended, c.nodeDirty = false, false
	c.waitingCertificate = false
	return nil
}
