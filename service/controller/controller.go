package controller

import (
	"context"
	"errors"
	"fmt"
	"reflect"
	"sync"
	"time"

	"github.com/XrayR-project/XrayR/api"
	"github.com/XrayR-project/XrayR/app/mydispatcher"
	"github.com/XrayR-project/XrayR/common/mylego"
	"github.com/XrayR-project/XrayR/common/trafficqueue"
	log "github.com/sirupsen/logrus"
	"github.com/xtls/xray-core/core"
	"github.com/xtls/xray-core/features/inbound"
	"github.com/xtls/xray-core/features/outbound"
	"github.com/xtls/xray-core/features/policy"
	"github.com/xtls/xray-core/features/stats"
	"google.golang.org/protobuf/proto"
)

type LimitInfo struct {
	end               int64
	currentSpeedLimit int
	originSpeedLimit  uint64
}

// Controller serializes node updates, reports and certificate renewal in one
// cancellable worker. mu also protects snapshots taken by reload and shutdown.
type Controller struct {
	trafficQueue             *trafficqueue.Queue
	appliedConfigRevision    string
	appliedRulesRevision     string
	syncError                string
	trafficError             string
	storageError             string
	pendingCertificateStatus *api.CertificateStatus
	waitingCertificate       bool
	lifecycle                sync.Mutex
	mu                       sync.Mutex
	server                   *core.Instance
	config                   *Config
	clientInfo               api.ClientInfo
	apiClient                api.API
	nodeInfo                 *api.NodeInfo
	Tag                      string
	userList                 *[]api.UserInfo
	plans                    []handlerPlan
	cleanupPlans             []handlerPlan // Owned handlers left by an unsuccessful install.
	nodeDirty                bool          // Cached node needs cleanup and reinstallation.
	suspended                bool          // Explicitly disabled by the panel; keep polling.
	rules                    []api.DetectRule
	limitedUsers             map[api.UserInfo]LimitInfo
	warnedUsers              map[api.UserInfo]int
	trafficUsers             map[string]api.UserInfo
	trafficSample            time.Time
	pending                  map[int]api.UserTraffic
	pendingDetect            map[api.DetectResult]bool
	ibm                      inbound.Manager
	obm                      outbound.Manager
	stm                      stats.Manager
	pm                       policy.Manager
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
		server: server, config: config, apiClient: client,
		clientInfo:    info,
		ibm:           server.GetFeature(inbound.ManagerType()).(inbound.Manager),
		obm:           server.GetFeature(outbound.ManagerType()).(outbound.Manager),
		stm:           server.GetFeature(stats.ManagerType()).(stats.Manager),
		pm:            server.GetFeature(policy.ManagerType()).(policy.Manager),
		dispatcher:    server.GetFeature(mydispatcher.Type()).(*mydispatcher.DefaultDispatcher),
		logger:        log.WithFields(log.Fields{"Host": api.SafeHost(info.APIHost), "Type": info.NodeType, "ID": info.NodeID}),
		limitedUsers:  make(map[api.UserInfo]LimitInfo),
		warnedUsers:   make(map[api.UserInfo]int),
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
	c.Tag = c.buildNodeTag()
	c.plans, err = c.prepareNode(node, c.Tag)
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
	if c.prepared && !c.suspended {
		c.appliedConfigRevision = c.nodeInfo.ConfigRevision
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
	if c.ctx == nil || c.ctx.Err() != nil {
		c.ctx, c.cancel = context.WithCancel(context.Background())
		c.bindContext(c.ctx)
	}
	if c.suspended && c.waitingCertificate && len(c.plans) == 0 {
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
		if err := c.installNode(c.nodeInfo, c.userList, c.Tag, c.plans); err != nil {
			return err
		}
	}
	if err := c.UpdateRule(c.Tag, c.rules); err != nil {
		return err
	}
	c.running = true
	if !c.suspended {
		c.appliedConfigRevision = c.nodeInfo.ConfigRevision
	}
	if revision := c.fetchedRulesRevision(); revision != "" {
		c.appliedRulesRevision = revision
	}
	c.trafficSample = time.Now()
	c.wg.Add(1)
	go c.run()
	return nil
}

func (c *Controller) run() {
	defer c.wg.Done()
	ticker := time.NewTicker(time.Duration(c.config.UpdatePeriodic) * time.Second)
	defer ticker.Stop()
	lastCert := time.Now()
	c.reportRuntime()
	for {
		select {
		case <-c.ctx.Done():
			return
		case <-ticker.C:
			for i, execute := range []func() error{c.nodeInfoMonitor, c.userInfoMonitor} {
				if c.ctx.Err() != nil {
					return
				}
				err := execute()
				c.mu.Lock()
				if i == 0 {
					c.syncError = ""
					if err != nil {
						c.syncError = "configuration_sync_failed"
					}
				} else {
					c.trafficError = ""
					if err != nil {
						c.trafficError = "report_failed"
					}
				}
				c.mu.Unlock()
				if err != nil {
					c.logger.WithError(err).Warn("Periodic update failed; will retry")
				}
			}
			c.reportRuntime()
			if time.Since(lastCert) >= time.Duration(c.config.UpdatePeriodic)*time.Minute {
				if c.ctx.Err() != nil {
					return
				}
				if err := c.certMonitor(); err != nil {
					c.logger.WithError(err).Warn("Certificate renewal failed")
				}
				lastCert = time.Now()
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
	defer c.mu.Unlock()
	if !c.running {
		return nil
	}
	c.running = false
	var errs []error
	errs = append(errs, c.uninstallNode(c.cleanupPlans), c.uninstallNode(c.plans))
	// Use a fresh, bounded context for the final report after cancelling polls.
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	c.bindContext(ctx)
	c.collectTraffic()
	errs = append(errs, c.flushTraffic())
	errs = append(errs, c.DeleteInboundLimiter(c.Tag))
	c.reportRuntimeLocked()
	return errors.Join(errs...)
}

func (c *Controller) nodeInfoMonitor() (err error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	defer func() {
		if err != nil {
			if client, ok := c.apiClient.(api.CacheInvalidator); ok {
				client.InvalidateCache()
			}
		}
	}()
	if c.nodeDirty {
		repair := c.restoreNode
		if c.suspended {
			repair = c.suspendNode
		}
		if err := repair(); err != nil {
			return err
		}
	}
	node, err := c.apiClient.GetNodeInfo()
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
	users, err := c.apiClient.GetUserList()
	if err != nil {
		var unavailable *api.NodeUnavailableError
		if errors.As(err, &unavailable) {
			return errors.Join(err, c.suspendNode())
		}
		if err.Error() != api.UserNotModified {
			return err
		}
		users = c.userList
	}
	if err := validateNode(node, users); err != nil {
		return err
	}
	if c.suspended {
		if err := c.resumeNode(node, users); err != nil {
			return err
		}
	} else if certificateOnlyChange(c.nodeInfo, node) {
		plans, e := c.prepareNode(node, c.Tag)
		if e != nil {
			return e
		}
		if listenerSettingsChanged(c.plans, plans) {
			if e = c.replaceNode(node, users); e != nil {
				return e
			}
		} else {
			c.nodeInfo = node
			c.plans = plans
			for _, p := range plans {
				if p.certificate != nil {
					status := *p.certificate
					c.pendingCertificateStatus = &status
					break
				}
			}
			if e = c.syncUsers(users); e != nil {
				return e
			}
			c.flushCertificateStatus()
		}
	} else if !reflect.DeepEqual(c.nodeInfo, node) {
		if err := c.replaceNode(node, users); err != nil {
			return err
		}
	} else if err := c.syncUsers(users); err != nil {
		return err
	}
	if c.prepared && !c.suspended {
		c.appliedConfigRevision = c.nodeInfo.ConfigRevision
	}
	if !c.config.DisableGetRule {
		rules, err := c.apiClient.GetNodeRule()
		if err != nil {
			if err.Error() == api.RuleNotModified {
				return nil
			}
			return err
		}
		if rules == nil {
			return errors.New("panel returned nil rules")
		}
		if err := c.UpdateRule(c.Tag, *rules); err != nil {
			return err
		}
		c.rules = *rules // An empty list explicitly removes old rules.
		c.appliedRulesRevision = c.fetchedRulesRevision()
	}
	return nil
}

func (c *Controller) userInfoMonitor() error {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.collectTraffic()
	c.flushCertificateStatus()
	if c.suspended {
		return c.flushTraffic()
	}
	var errs []error
	errs = append(errs, c.flushTraffic())
	online, err := c.GetOnlineDevice(c.Tag)
	if err == nil {
		err = c.apiClient.ReportNodeOnlineUsers(online)
	}
	errs = append(errs, err)
	err = nil
	if len(c.pendingDetect) < 4096 {
		var detected *[]api.DetectResult
		detected, err = c.GetDetectResult(c.Tag)
		if err == nil {
			for _, result := range *detected {
				c.pendingDetect[result] = true
			}
		}
	}
	if err == nil {
		for len(c.pendingDetect) > 0 {
			results := make([]api.DetectResult, 0, 200)
			for result := range c.pendingDetect {
				results = append(results, result)
				if len(results) == 200 {
					break
				}
			}
			if err = c.apiClient.ReportIllegal(&results); err != nil {
				break
			}
			for _, result := range results {
				delete(c.pendingDetect, result)
			}
		}
	}
	errs = append(errs, err)
	return errors.Join(errs...)
}

func (c *Controller) buildNodeTag() string {
	return fmt.Sprintf("%s_%s_%d", c.nodeInfo.NodeType, c.config.ListenIP, c.nodeInfo.Port)
}

func (c *Controller) certMonitor() error {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.suspended {
		return nil
	}
	if !c.nodeInfo.EnableTLS || c.nodeInfo.EnableREALITY {
		return nil
	}
	if c.nodeInfo.Certificate != nil {
		plans, err := c.prepareNode(c.nodeInfo, c.Tag)
		if err != nil {
			return err
		}
		if listenerSettingsChanged(c.plans, plans) {
			return c.replaceNode(c.nodeInfo, c.userList)
		}
		return nil
	}
	if c.config.CertConfig == nil {
		return nil
	}
	switch c.config.CertConfig.CertMode {
	case "dns", "http", "tls":
		lego, err := mylego.New(c.config.CertConfig)
		if err != nil {
			return err
		}
		_, _, _, err = lego.RenewCert()
		if err != nil {
			return err
		}
	case "file":
	default:
		return nil
	}
	plans, err := c.prepareNode(c.nodeInfo, c.Tag)
	if err != nil {
		return err
	}
	if listenerSettingsChanged(c.plans, plans) {
		return c.replaceNode(c.nodeInfo, c.userList)
	}
	return nil
}

func listenerSettingsChanged(old, next []handlerPlan) bool {
	if len(old) != len(next) {
		return true
	}
	for i := range next {
		if !proto.Equal(old[i].in.ReceiverSettings, next[i].in.ReceiverSettings) {
			return true
		}
	}
	return false
}

func validateNode(node *api.NodeInfo, users *[]api.UserInfo) error {
	if node == nil || node.Port == 0 || node.Port > 65535 {
		return errors.New("node port must be between 1 and 65535")
	}
	if users == nil {
		return errors.New("panel returned nil user list")
	}
	seen := make(map[int]bool)
	for _, u := range *users {
		if seen[u.UID] {
			return fmt.Errorf("duplicate user ID %d", u.UID)
		}
		seen[u.UID] = true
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
