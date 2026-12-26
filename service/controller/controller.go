package controller

import (
	"context"
	"errors"
	"fmt"
	"reflect"
	"sync"
	"time"

	"github.com/Albert-Zhan/relay-node/api"
	"github.com/Albert-Zhan/relay-node/app/mydispatcher"
	"github.com/Albert-Zhan/relay-node/common/egress"
	"github.com/Albert-Zhan/relay-node/common/poll"
	"github.com/Albert-Zhan/relay-node/common/trafficqueue"
	log "github.com/sirupsen/logrus"
	"github.com/xtls/xray-core/core"
	"github.com/xtls/xray-core/features/inbound"
	"github.com/xtls/xray-core/features/outbound"
	"github.com/xtls/xray-core/features/stats"
	"google.golang.org/protobuf/proto"
)

// Controller owns independent configuration, reporting and audit persistence
// workers. mu protects state; panel requests release it while in flight.
type Controller struct {
	lifetime                 context.Context
	refreshMu                sync.Mutex
	resource                 string
	hinted                   bool
	refresh                  chan struct{}
	routingConfig            *egress.Config
	attemptedRoutingRevision string
	appliedRoutingRevision   string
	routingError             string
	waitingRouting           bool // Cold-start route failures keep only this node closed.
	auditError               string
	auditStorageError        string
	auditDropPending         int64
	auditDropSeen            int64
	trafficQueue             *trafficqueue.Queue
	appliedUsersRevision     string
	usersError               string
	appliedConfigRevision    string
	appliedRulesRevision     string
	syncError                string
	trafficError             string
	storageError             string
	pendingCertificateStatus *api.CertificateStatus
	waitingCertificate       bool
	warnedExpiry             time.Time
	lifecycle                sync.Mutex
	mu                       sync.Mutex
	server                   *core.Instance
	config                   *Config
	clientInfo               api.ClientInfo
	apiClient                api.API
	nodeInfo                 *api.NodeInfo
	Tag                      string
	userList                 *[]api.UserInfo
	plan                     *handlerPlan
	cleanupPlans             []handlerPlan // Owned handlers left by an unsuccessful install.
	nodeDirty                bool          // Cached node needs cleanup and reinstallation.
	suspended                bool          // Explicitly disabled by the panel; keep polling.
	rules                    []api.DetectRule
	trafficUsers             map[string]api.UserInfo
	trafficIndex             map[int]*api.UserInfo
	trafficIndexSource       *[]api.UserInfo
	trafficCounters          map[string]trafficCounterNames
	pending                  map[int]api.UserTraffic

	pendingDetect map[api.DetectResult]bool
	ibm           inbound.Manager
	obm           outbound.Manager
	stm           stats.Manager
	dispatcher    *mydispatcher.DefaultDispatcher
	logger        *log.Entry
	ctx           context.Context
	cancel        context.CancelFunc
	wg            sync.WaitGroup
	prepared      bool
	running       bool
}

func New(server *core.Instance, client api.API, config *Config) *Controller {
	info := client.Describe()
	if config != nil {
		copyConfig := *config
		if g := config.GlobalDeviceLimitConfig; g != nil && g.Namespace == "" {
			copyGlobal := *g
			copyGlobal.Namespace = info.APIHost
			copyConfig.GlobalDeviceLimitConfig = &copyGlobal
		}
		config = &copyConfig
	}
	return &Controller{
		refresh: make(chan struct{}, 1),
		server:  server, config: config, apiClient: client,
		clientInfo:    info,
		ibm:           server.GetFeature(inbound.ManagerType()).(inbound.Manager),
		obm:           server.GetFeature(outbound.ManagerType()).(outbound.Manager),
		stm:           server.GetFeature(stats.ManagerType()).(stats.Manager),
		dispatcher:    server.GetFeature(mydispatcher.Type()).(*mydispatcher.DefaultDispatcher),
		logger:        log.WithFields(log.Fields{"Host": api.SafeHost(info.APIHost), "Type": info.NodeType, "ID": info.NodeID}),
		trafficUsers:  make(map[string]api.UserInfo),
		pending:       make(map[int]api.UserTraffic),
		pendingDetect: make(map[api.DetectResult]bool),
	}
}

func (c *Controller) bindContext(ctx context.Context) {
	if client, ok := c.apiClient.(api.ContextClient); ok {
		client.SetContext(ctx)
	}
}

// Prepare fetches and validates a complete node without opening its listener.
func (c *Controller) Prepare() error {
	return c.PrepareContext(context.Background())
}

// PrepareContext lets a machine cancel an in-flight join during shutdown.
func (c *Controller) PrepareContext(parent context.Context) error {
	c.lifecycle.Lock()
	defer c.lifecycle.Unlock()
	if c.prepared {
		return nil
	}
	if c.config == nil || c.config.UpdatePeriodic <= 0 {
		return errors.New("UpdatePeriodic must be positive")
	}
	c.ctx, c.cancel = context.WithCancel(parent)
	c.bindContext(c.ctx)
	if client, ok := c.apiClient.(api.CacheInvalidator); ok {
		client.InvalidateCache()
	}
	node, err := c.apiClient.GetNodeInfo()
	if err != nil {
		return err
	}
	users, err := c.apiClient.GetUserList()
	if err != nil {
		return err
	}
	if err := validateNode(node, users); err != nil {
		return err
	}
	c.nodeInfo, c.userList = node, users
	c.Tag = c.nodeTag()
	if err := c.fetchRouting(); err != nil {
		c.waitingRouting = true
		c.logger.WithError(err).Warn("Managed routing is unavailable; this node will retry without a listener")
	}
	c.plan, err = c.prepareNode(node, c.Tag)
	if err != nil {
		var pending *api.CertificatePendingError
		if !errors.As(err, &pending) {
			return err
		}
		c.suspended, c.waitingCertificate = true, true
		c.logger.Warn("Managed certificate is pending; this node will retry without a listener")
	}
	if err := c.validateUsers(users, node); err != nil {
		return err
	}
	rules, err := c.apiClient.GetNodeRule()
	if err != nil {
		return err
	}
	if rules == nil {
		return errors.New("panel returned nil rule list")
	}
	c.rules = *rules
	c.prepared = true
	return nil
}

func (c *Controller) Start() error { return c.StartContext(context.Background()) }
func (c *Controller) StartContext(parent context.Context) error {
	if err := parent.Err(); err != nil {
		return err
	}
	if err := c.PrepareContext(parent); err != nil {
		return err
	}
	c.lifecycle.Lock()
	defer c.lifecycle.Unlock()
	if c.running {
		return nil
	}
	if err := c.ReserveListener(); err != nil {
		return err
	}
	if err := parent.Err(); err != nil {
		return err
	}
	c.lifetime = parent
	if c.ctx == nil || c.ctx.Err() != nil {
		c.ctx, c.cancel = context.WithCancel(parent)
		c.bindContext(c.ctx)
	}
	// Reject invalid rules before opening a listener, even when a dynamic
	// assignment fails and its siblings keep using this core.
	if err := c.dispatcher.RuleManager.UpdateRule(c.Tag, c.rules); err != nil {
		return err
	}
	if c.waitingRouting {
		// Keep the configuration and reporting workers alive, without a listener.
	} else if c.suspended && c.waitingCertificate && c.plan == nil {
		// Start the polling worker while issuance is pending, without opening TLS.
	} else if c.suspended {
		if err := c.suspendNode(); err != nil {
			return err
		}
	} else if len(c.cleanupPlans) > 0 || c.nodeDirty {
		if err := c.restoreNode(); err != nil {
			return err
		}
	} else {
		if err := c.installNode(c.nodeInfo, c.userList, c.Tag, c.plan); err != nil {
			var routing *routingActivationError
			if !errors.As(err, &routing) {
				return err
			}
			c.waitingRouting = true
			c.nodeDirty = len(c.cleanupPlans) > 0
			c.routingError = "routing_apply_failed"
			c.logger.WithError(err).Warn("Managed routing activation failed; this node will retry without a listener")
		}
	}
	c.running = true
	if !c.suspended && !c.waitingRouting {
		c.appliedConfigRevision = c.nodeInfo.ConfigRevision
		if revision := c.fetchedUsersRevision(); revision != "" {
			c.appliedUsersRevision = revision
		}
	}
	if revision := c.fetchedRulesRevision(); revision != "" {
		c.appliedRulesRevision = revision
	}
	c.wg.Add(4)
	go c.run()
	go c.runReports()
	go c.runAudit()
	go c.runEgress()
	return nil
}

func (c *Controller) run() {
	defer c.wg.Done()
	schedule := poll.New(time.Duration(c.config.UpdatePeriodic)*time.Second, c.Identity()+"|configuration")
	defer schedule.Stop()
	lastFull := time.Now()
	for {
		pushed, ok := schedule.Next(c.ctx, c.refresh)
		if !ok {
			return
		}
		c.refreshMu.Lock()
		resource := c.resource
		c.resource = ""
		c.hinted = false
		c.refreshMu.Unlock()
		// A stream of partial hints must never starve the normal fallback pass.
		if !pushed || time.Since(lastFull) >= time.Duration(c.config.UpdatePeriodic)*time.Second {
			resource = ""
		}
		if resource == "" {
			lastFull = time.Now()
		}
		err := c.syncResource(resource)
		if resource == "" && (err == nil || !c.RoutingPending()) {
			c.syncRouting()
		}
		c.mu.Lock()
		c.syncError = ""
		if err != nil {
			c.syncError = "configuration_sync_failed"
		}
		c.mu.Unlock()
		if err != nil {
			c.logger.WithError(err).Warn("Configuration sync failed; will retry")
		}

	}
}
func (c *Controller) runReports() {
	defer c.wg.Done()
	schedule := poll.New(time.Duration(c.config.UpdatePeriodic)*time.Second, c.Identity()+"|reports")
	defer schedule.Stop()
	for {
		c.reportCycle()
		if !schedule.Wait(c.ctx) {
			return
		}
	}
}
func (c *Controller) runAudit() {
	defer c.wg.Done()
	ticker := time.NewTicker(min(5*time.Second, time.Duration(c.config.UpdatePeriodic)*time.Second))
	defer ticker.Stop()
	for {
		select {
		case <-c.ctx.Done():
			return
		case <-ticker.C:
			c.mu.Lock()
			err := c.persistAudit()
			c.mu.Unlock()
			if err != nil {
				c.logger.Warn("Audit persistence failed; buffered events retained")
			}
		}
	}
}
func (c *Controller) nodeInfoMonitor() error { return c.syncResource("") }

// Only account operations should set this status. A failed listener
// replacement is reported by the configuration worker independently.
func (c *Controller) userApplyFailure(err error) error {
	c.usersError = "users_apply_failed"
	return err
}

func (c *Controller) syncResource(resource string) (err error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	defer func() {
		if err != nil {
			if client, ok := c.apiClient.(api.CacheInvalidator); ok {
				client.InvalidateCache()
			}
		}
	}()
	if !c.suspended && !c.nodeDirty && !c.waitingRouting && c.syncError == "" && c.nodeInfo != nil && c.prepared {
		switch resource {
		case "rules":
			return c.syncRulesLocked()
		case "users":
			users, e := withoutStateLock(c, c.apiClient.GetUserList)
			if e != nil {
				if e.Error() == api.UserNotModified {
					return nil
				}
				c.usersError = "users_fetch_failed"
				var denied *api.NodeUnavailableError
				if errors.As(e, &denied) {
					return errors.Join(e, c.suspendNode())
				}
				return e
			}
			if e = validateUserIDs(users); e != nil {
				return c.userApplyFailure(e)
			}
			if e = c.syncAuthorizedUsers(users); e != nil {
				return e
			}
			c.appliedUsersRevision = c.fetchedUsersRevision()
			c.usersError = ""
			return nil
		}
	}
	if c.nodeDirty {
		repair := c.restoreNode
		if c.suspended || c.waitingRouting {
			repair = c.suspendNode
		}
		if err := repair(); err != nil {
			return err
		}
		c.keepCurrentListener()
	}
	if err := c.checkCertificate(time.Now()); err != nil {
		return err
	}
	node, err := withoutStateLock(c, c.apiClient.GetNodeInfo)
	if err != nil {
		var unavailable *api.NodeUnavailableError
		if errors.As(err, &unavailable) {
			return errors.Join(err, c.suspendNode())
		}
		if err.Error() != api.NodeNotModified {
			return err
		}
		node = c.nodeInfo
	}
	users, err := withoutStateLock(c, c.apiClient.GetUserList)
	usersUnchanged := false
	if err != nil {
		c.usersError = "users_fetch_failed"
		var unavailable *api.NodeUnavailableError
		if errors.As(err, &unavailable) {
			return errors.Join(err, c.suspendNode())
		}
		if err.Error() != api.UserNotModified {
			return err
		}
		users = c.userList
		usersUnchanged = true
		c.usersError = ""
	}
	if !usersUnchanged {
		if err := validateUserIDs(users); err != nil {
			return c.userApplyFailure(err)
		}
	}
	active := !c.waitingRouting && !c.suspended && c.nodeInfo != nil
	if err := validateNodeInfo(node); err != nil {
		// An unsupported candidate must not delay a valid revocation.
		if active && !usersUnchanged {
			return errors.Join(err, c.restrictRollbackUsers(users))
		}
		return err
	}
	if active {
		// A speed-only change must not close the listener or replace its buckets.
		if c.nodeInfo.SpeedLimit != node.SpeedLimit {
			if e := c.dispatcher.Limiter.UpdateNodeLimit(c.Tag, node.SpeedLimit); e != nil {
				return e
			}
			current := *c.nodeInfo
			current.SpeedLimit = node.SpeedLimit
			c.nodeInfo = &current
		}
		if c.nodeInfo == node || sameNodeSettings(c.nodeInfo, node) {
			c.nodeInfo = node
		} else if !usersUnchanged && !certificateOnlyChange(c.nodeInfo, node) {
			if err := c.restrictRollbackUsers(users); err != nil {
				return err
			}
		}
	}
	if c.waitingRouting {
		// Fresh node/user responses authorize a later routing recovery. Do not
		// install users or a listener until syncRouting validates the candidate.
		if err := c.dispatcher.ClaimListeners(c.Tag, c.listeners(node)...); err != nil {
			return err
		}
		defer c.keepCurrentListener()
		c.plan = nil
		c.nodeInfo, c.userList = node, users
		c.suspended = false
	} else if c.suspended {
		if err := c.resumeNode(node, users); err != nil {
			return err
		}
	} else if !c.certificateCurrent(node) && certificateOnlyChange(c.nodeInfo, node) {
		// A pending certificate rotation must not delay user revocations on
		// the still-active listener. The protocol and account format match.
		if err := c.syncAuthorizedUsers(users); err != nil {
			return err
		}
		c.appliedUsersRevision = c.fetchedUsersRevision()
		c.usersError = ""
		plan, e := c.prepareNodeLocked(node, c.Tag)
		if e != nil {
			return e
		}
		if listenerSettingsChanged(c.plan, plan) {
			if e = c.replaceNode(node, users, plan); e != nil {
				return e
			}
		} else {
			c.nodeInfo = node
			c.plan = plan
			c.stageCertificate(plan)
		}
	} else if !reflect.DeepEqual(c.nodeInfo, node) {
		if err := c.replaceNode(node, users, nil); err != nil {
			return err
		}
	} else if err := c.syncAuthorizedUsers(users); err != nil {
		return err
	}
	if c.prepared && !c.suspended && !c.waitingRouting {
		c.appliedConfigRevision = c.nodeInfo.ConfigRevision
		c.appliedUsersRevision = c.fetchedUsersRevision()
		c.usersError = ""
	}
	return c.syncRulesLocked()
}

func (c *Controller) syncRulesLocked() error {
	rules, e := withoutStateLock(c, c.apiClient.GetNodeRule)
	if e != nil {
		if e.Error() == api.RuleNotModified {
			return nil
		}
		var denied *api.NodeUnavailableError
		if errors.As(e, &denied) {
			return errors.Join(e, c.suspendNode())
		}
		return e
	}
	if rules == nil {
		return errors.New("panel returned nil rules")
	}
	if e = c.dispatcher.RuleManager.UpdateRule(c.Tag, *rules); e != nil {
		return e
	}
	c.rules = *rules
	c.appliedRulesRevision = c.fetchedRulesRevision()
	return nil
}

// withoutStateLock runs I/O against an immutable request snapshot. Callers hold mu.
func withoutStateLock[T any](c *Controller, request func() (T, error)) (T, error) {
	c.mu.Unlock()
	defer c.mu.Lock()
	return request()
}
func sendWithoutStateLock(c *Controller, request func() error) error {
	_, err := withoutStateLock(c, func() (struct{}, error) { return struct{}{}, request() })
	return err
}
func (c *Controller) requestClient(ctx context.Context) api.API {
	if client, ok := c.apiClient.(api.ContextView); ok {
		return client.WithContext(ctx)
	}
	return c.apiClient
}
func (c *Controller) reportCycle() {
	ctx, cancel := context.WithTimeout(c.ctx, 10*time.Second)
	defer cancel()
	runtimeCtx, finishRuntime := context.WithTimeout(ctx, time.Second)
	c.reportRuntimeContext(runtimeCtx)
	finishRuntime()
	err := c.userInfoMonitorContext(ctx)
	c.mu.Lock()
	c.trafficError = ""
	if err != nil {
		c.trafficError = "report_failed"
	}
	c.mu.Unlock()
	if err != nil && c.ctx.Err() == nil {
		c.logger.WithError(err).Warn("Report cycle failed; will retry")
	}
}
func (c *Controller) userInfoMonitorContext(ctx context.Context) error {
	c.mu.Lock()
	c.collectTraffic()
	c.mu.Unlock()
	certificateCtx, finishCertificate := context.WithTimeout(ctx, time.Second)
	c.flushCertificateStatus(certificateCtx)
	finishCertificate()
	// Independent sub-budgets prevent a traffic backlog from starving audit reports.
	trafficCtx, cancel := context.WithTimeout(ctx, 3*time.Second)
	trafficErr := c.flushTrafficContext(trafficCtx)
	cancel()
	auditCtx, cancel := context.WithTimeout(ctx, 3*time.Second)
	auditErr := c.flushAuditContext(auditCtx)
	cancel()
	c.mu.Lock()
	if c.suspended || c.waitingRouting || c.nodeDirty {
		c.mu.Unlock()
		return errors.Join(trafficErr, auditErr)
	}
	online, onlineErr := c.dispatcher.Limiter.GetOnlineDevice(c.Tag)
	c.mu.Unlock()
	if onlineErr == nil {
		onlineErr = c.requestClient(ctx).ReportNodeOnlineUsers(online)
	}
	return errors.Join(trafficErr, auditErr, onlineErr)
}

func listenerSettingsChanged(old, next *handlerPlan) bool {
	if old == nil || next == nil {
		return old != next
	}
	if (old.in6 == nil) != (next.in6 == nil) || old.in6 != nil && !proto.Equal(old.in6.ReceiverSettings, next.in6.ReceiverSettings) {
		return true
	}
	return !proto.Equal(old.in.ReceiverSettings, next.in.ReceiverSettings)
}

func validateNode(node *api.NodeInfo, users *[]api.UserInfo) error {
	if err := validateNodeInfo(node); err != nil {
		return err
	}
	return validateUserIDs(users)
}

func validateUserIDs(users *[]api.UserInfo) error {
	if users == nil {
		return errors.New("panel returned nil user list")
	}
	seen := make(map[int]bool, len(*users))
	for _, u := range *users {
		if seen[u.UID] {
			return fmt.Errorf("duplicate user ID %d", u.UID)
		}
		seen[u.UID] = true
	}
	return nil
}

func validateNodeInfo(node *api.NodeInfo) error {
	if node == nil || node.Port == 0 || node.Port > 65535 {
		return errors.New("node port must be between 1 and 65535")
	}
	return nil
}

func (c *Controller) addNewUser(users *[]api.UserInfo, node *api.NodeInfo) error {
	built, err := c.protocolUsers(users, node)
	if err != nil {
		return err
	}
	return c.addUsers(built, c.Tag)
}

// Refresh coalesces push hints with the regular polling worker. There is
// only one writer for node configuration, revisions, and cached ETags.
func (c *Controller) Refresh() { c.RefreshResource("") }
func (c *Controller) RefreshResource(resource string) {
	if resource != "users" && resource != "rules" {
		resource = ""
	}
	c.refreshMu.Lock()
	defer c.refreshMu.Unlock()
	if c.hinted && c.resource != resource {
		resource = ""
	}
	c.hinted = true
	c.resource = resource
	select {
	case c.refresh <- struct{}{}:
	default:
	}
}
func (c *Controller) NodeID() int { return c.clientInfo.NodeID }
