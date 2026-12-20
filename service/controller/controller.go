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
	memoryBatch              *trafficqueue.Batch
	pendingDetect            map[api.DetectResult]bool
	ibm                      inbound.Manager
	obm                      outbound.Manager
	stm                      stats.Manager
	dispatcher               *mydispatcher.DefaultDispatcher
	logger                   *log.Entry
	ctx                      context.Context
	cancel                   context.CancelFunc
	wg                       sync.WaitGroup
	prepared                 bool
	running                  bool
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
	c.lifecycle.Lock()
	defer c.lifecycle.Unlock()
	if c.prepared {
		return nil
	}
	if c.config == nil || c.config.UpdatePeriodic <= 0 {
		return errors.New("UpdatePeriodic must be positive")
	}
	c.ctx, c.cancel = context.WithCancel(context.Background())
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
	if !c.config.DisableGetRule {
		rules, err := c.apiClient.GetNodeRule()
		if err != nil {
			return err
		}
		if rules == nil {
			return errors.New("panel returned nil rule list")
		}
		c.rules = *rules
	}
	c.prepared = true
	return nil
}

func (c *Controller) Start() error {
	if err := c.Prepare(); err != nil {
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
	if c.ctx == nil || c.ctx.Err() != nil {
		c.ctx, c.cancel = context.WithCancel(context.Background())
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
	if c.config.PushEnabled {
		if client, ok := c.apiClient.(interface{ Watch(context.Context, func()) }); ok {
			c.wg.Add(1)
			go func() { defer c.wg.Done(); client.Watch(c.ctx, c.Refresh) }()
		}
	}
	return nil
}

func (c *Controller) run() {
	defer c.wg.Done()
	schedule := newPollSchedule(time.Duration(c.config.UpdatePeriodic)*time.Second, c.Identity()+"|configuration")
	defer schedule.Stop()
	for schedule.wait(c.ctx, c.refresh) {
		err := c.nodeInfoMonitor()
		if err == nil || !c.RoutingPending() {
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
	schedule := newPollSchedule(time.Duration(c.config.UpdatePeriodic)*time.Second, c.Identity()+"|reports")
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
func (c *Controller) Close() error {
	c.lifecycle.Lock()
	defer c.lifecycle.Unlock()
	if c.cancel != nil {
		c.cancel()
	}
	c.wg.Wait()
	c.mu.Lock()
	if !c.running {
		c.mu.Unlock()
		return nil
	}
	c.running = false
	var errs []error
	errs = append(errs, c.cleanupHandlers())
	// Use a fresh, bounded context for the final report after cancelling polls.
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	c.bindContext(ctx)
	c.collectTraffic()
	c.mu.Unlock()
	errs = append(errs, c.flushTrafficContext(ctx), c.flushAuditFinalContext(ctx))
	c.mu.Lock()
	errs = append(errs, c.dispatcher.Limiter.DeleteInboundLimiter(c.Tag))
	c.mu.Unlock()
	c.reportRuntimeContext(ctx)
	return errors.Join(errs...)
}

func (c *Controller) nodeInfoMonitor() (err error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	applyingUsers := false
	defer func() {
		if applyingUsers && err != nil {
			c.usersError = "users_apply_failed"
		}
		if err != nil {
			if client, ok := c.apiClient.(api.CacheInvalidator); ok {
				client.InvalidateCache()
			}
		}
	}()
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
	applyingUsers = true
	if !usersUnchanged {
		if err := validateUserIDs(users); err != nil {
			return err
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
		if err := c.dispatcher.ClaimListener(c.Tag, c.listener(node)); err != nil {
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
		applyingUsers = false
		c.appliedUsersRevision = c.fetchedUsersRevision()
		c.usersError = ""
		plan, e := c.prepareNodeLocked(node, c.Tag)
		if e != nil {
			return e
		}
		if listenerSettingsChanged(c.plan, plan) {
			if e = c.replaceNode(node, users); e != nil {
				return e
			}
		} else {
			c.nodeInfo = node
			c.plan = plan
			c.stageCertificate(plan)
		}
	} else if !reflect.DeepEqual(c.nodeInfo, node) {
		if err := c.replaceNode(node, users); err != nil {
			return err
		}
	} else if err := c.syncAuthorizedUsers(users); err != nil {
		return err
	}
	applyingUsers = false
	if c.prepared && !c.suspended && !c.waitingRouting {
		c.appliedConfigRevision = c.nodeInfo.ConfigRevision
		c.appliedUsersRevision = c.fetchedUsersRevision()
		c.usersError = ""
	}
	if !c.config.DisableGetRule {
		rules, err := withoutStateLock(c, c.apiClient.GetNodeRule)
		if err != nil {
			if err.Error() == api.RuleNotModified {
				return nil
			}
			return err
		}
		if rules == nil {
			return errors.New("panel returned nil rules")
		}
		if err := c.dispatcher.RuleManager.UpdateRule(c.Tag, *rules); err != nil {
			return err
		}
		c.rules = *rules // An empty list explicitly removes old rules.
		c.appliedRulesRevision = c.fetchedRulesRevision()
	}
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

// AnyTLSEnabled reports whether this binary supports AnyTLS in offline checks.
func AnyTLSEnabled() bool { return anyTLSAvailable() == nil }

func validateNodeInfo(node *api.NodeInfo) error {
	if node == nil || node.Port == 0 || node.Port > 65535 {
		return errors.New("node port must be between 1 and 65535")
	}
	if node.NodeType == "AnyTLS" {
		return anyTLSAvailable()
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
func (c *Controller) Refresh() {
	select {
	case c.refresh <- struct{}{}:
	default:
	}
}
func (c *Controller) NodeID() int { return c.clientInfo.NodeID }

// Detach retires a dynamically assigned node without stopping its siblings.
func (c *Controller) Detach() error {
	err := c.Close()
	if c.Tag == "" {
		return err
	}
	c.dispatcher.ForgetNode(c.Tag)
	c.dispatcher.RuleManager.Forget(c.Tag)
	if mgr := c.dispatcher.Egress; mgr != nil {
		err = errors.Join(err, mgr.Apply(context.Background(), c.Identity(), c.Tag, egress.Config{Version: egress.Version, FailurePolicy: "block"}, false))
	}
	return err
}
