package relaypanel

import (
	"context"
	"encoding/json/v2"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strconv"
	"sync"
	"time"

	"github.com/Albert-Zhan/relay-node/api"
	"github.com/Albert-Zhan/relay-node/common/audit"
	"github.com/Albert-Zhan/relay-node/common/egress"
)

// APIClient scopes machine credentials to discovery or one assigned node.
type APIClient struct {
	link          *ControlLink
	MachineID     int
	requestScope  context.Context
	state         *clientState
	initErr       error
	client        *http.Client
	APIHost       string
	NodeID        int
	Key           string
	LocalRuleList []api.DetectRule
	eTags         map[string]string
}

type clientState struct {
	snapshots    map[string]controlSnapshot
	checked      map[string]time.Time
	onlineMu     sync.Mutex
	onlineAfter  *api.OnlineUser
	mu           sync.RWMutex
	ctx          context.Context
	routing      *egress.Bundle
	auditVersion int
}

// New creates a node client. The controller owns retries and their batch IDs.
func New(apiConfig *api.Config) *APIClient {
	timeout := 5 * time.Second
	if apiConfig.Timeout > 0 {
		timeout = time.Duration(apiConfig.Timeout) * time.Second
	}
	client := &http.Client{Timeout: timeout, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	// Read local rule list
	localRuleList, localRuleErr := api.ReadLocalRules(apiConfig.RuleListPath)
	if len(apiConfig.PanelIPs) > 0 {
		localRuleErr = errors.Join(localRuleErr, pinPanelTransport(client, apiConfig))
	}

	return &APIClient{
		initErr:       localRuleErr,
		MachineID:     apiConfig.MachineID,
		state:         &clientState{},
		client:        client,
		NodeID:        apiConfig.NodeID,
		Key:           apiConfig.Key,
		APIHost:       apiConfig.APIHost,
		LocalRuleList: localRuleList,
		eTags:         make(map[string]string),
	}
}

func (c *APIClient) Describe() api.ClientInfo {
	return api.ClientInfo{APIHost: c.APIHost, NodeID: c.NodeID, NodeType: "RelayPanel"}
}

func (c *APIClient) fetch(path, resource, unchanged string, query url.Values) (*Response, string, error) {
	headers := http.Header{}
	if tag := c.etag(resource); tag != "" {
		headers.Set("If-None-Match", tag)
	}
	var response Response
	respHeaders, err := c.doJSON(http.MethodGet, path, query, nil, &response, headers)
	if errors.Is(err, errNotModified) {
		return nil, "", errors.New(unchanged)
	}
	if err != nil {
		return nil, "", err
	}
	if !response.OK || len(response.Data) == 0 || string(response.Data) == "null" {
		return nil, "", errors.New("missing panel response data")
	}
	tag := respHeaders.Get("ETag")
	if resource == "node" || resource == "users" {
		c.remember(path, tag, response.Data)
	}
	return &response, tag, nil
}

func (c *APIClient) report(path string, rows any) error {
	var ack struct {
		OK bool `json:"ok"`
	}
	_, err := c.doJSON(http.MethodPost, path, c.nodeQuery(), &PostData{Data: rows}, &ack, nil)
	if err != nil {
		return err
	}
	if !ack.OK {
		return errors.New("panel report was not acknowledged")
	}
	return nil
}

func (c *APIClient) nodeQuery() url.Values { return url.Values{"node_id": {strconv.Itoa(c.NodeID)}} }

// GetNodeInfo fetches the node configuration from RelayPanel.
func (c *APIClient) GetNodeInfo() (nodeInfo *api.NodeInfo, err error) {
	defer func() { err = api.WrapPanelError(err, c.NodeID, "fetch_node") }()
	if c.initErr != nil {
		return nil, c.initErr
	}
	response, tag, err := c.fetch(fmt.Sprintf("/api/node/v1/nodes/%d/info", c.NodeID), "node", api.NodeNotModified, nil)
	if err != nil {
		return nil, err
	}
	defer func() {
		if err == nil {
			c.setETag("node", tag)
		}
	}()
	nodeInfoResponse := new(NodeInfoResponse)

	if err := json.Unmarshal(response.Data, nodeInfoResponse); err != nil {
		return nil, fmt.Errorf("decode node configuration: %w", err)
	}

	nodeInfo, err = c.ParseNodeInfo(nodeInfoResponse)
	if err != nil {
		return nil, err
	}
	// Reject incomplete TLS snapshots before accepting their ETag. A binding
	// with revision zero is valid while the panel is issuing its first version.
	if nodeInfo.EnableTLS && nodeInfo.Certificate == nil {
		return nil, configurationError("TLS requires a managed certificate binding in RelayPanel")
	}
	c.state.mu.Lock()
	if c.state.auditVersion != nodeInfo.AuditRulesVersion {
		delete(c.eTags, "rules")
		c.state.auditVersion = nodeInfo.AuditRulesVersion
	}
	c.state.mu.Unlock()

	return nodeInfo, nil
}

// GetUserList fetches the authorized users of this node.
func (c *APIClient) GetUserList() (UserList *[]api.UserInfo, err error) {
	defer func() { err = api.WrapPanelError(err, c.NodeID, "fetch_users") }()
	if c.initErr != nil {
		return nil, c.initErr
	}
	response, tag, err := c.fetch("/api/node/v1/users", "users", api.UserNotModified, c.nodeQuery())
	if err != nil {
		return nil, err
	}
	defer func() {
		if err == nil {
			c.setETag("users", tag)
		}
	}()
	userListResponse := new([]UserResponse)

	if err := api.DecodeUserArray(response.Data, userListResponse); err != nil {
		return nil, fmt.Errorf("decode node users: %w", err)
	}
	userList, err := c.ParseUserListResponse(userListResponse)
	if err != nil {
		return nil, fmt.Errorf("parse user list: %w", err)
	}
	return userList, nil
}

// ReportNodeOnlineUsers reports online user ip
func (c *APIClient) ReportNodeOnlineUsers(onlineUserList *[]api.OnlineUser) (err error) {
	defer func() { err = api.WrapPanelError(err, c.NodeID, "report_online") }()
	return c.reportOnline(onlineUserList)
}

// GetNodeRule loads structured audit rules alongside local rules.
func (c *APIClient) GetNodeRule() (result *[]api.DetectRule, err error) {
	defer func() { err = api.WrapPanelError(err, c.NodeID, "fetch_rules") }()
	if c.initErr != nil {
		return nil, c.initErr
	}
	ruleList := append([]api.DetectRule{}, c.LocalRuleList...)
	auditVersion := c.auditVersion()
	query := c.nodeQuery()
	query.Set("audit_version", strconv.Itoa(auditVersion))
	response, tag, err := c.fetch("/api/node/v1/rules", "rules", api.RuleNotModified, query)
	if err != nil {
		return nil, err
	}
	defer func() {
		if err == nil {
			c.setRulesETag(auditVersion, tag)
		}
	}()
	ruleListResponse := new([]RuleItem)

	if err := json.Unmarshal(response.Data, ruleListResponse); err != nil {
		return nil, fmt.Errorf("decode audit rules: %w", err)
	}

	if len(*ruleListResponse)+len(ruleList) > audit.MaxRules {
		return nil, fmt.Errorf("too many audit rules")
	}
	for _, r := range *ruleListResponse {
		if r.ID <= 0 {
			return nil, fmt.Errorf("invalid panel rule ID")
		}
		if r.MatchType == "protocol" && auditVersion < 2 {
			return nil, fmt.Errorf("protocol rules require audit version 2")
		}
		matcher, e := audit.Compile(r.MatchType, r.Value, r.Action)
		if e != nil {
			return nil, fmt.Errorf("invalid panel rule %d: %w", r.ID, e)
		}
		ruleList = append(ruleList, api.DetectRule{ID: r.ID, Matcher: matcher, Action: r.Action})
	}
	return &ruleList, nil
}

// ReportIllegal reports the user illegal behaviors
func (c *APIClient) ReportIllegal(detectResultList *[]api.DetectResult) (err error) {
	defer func() { err = api.WrapPanelError(err, c.NodeID, "report_detection") }()

	if detectResultList == nil {
		return errors.New("audit event list is nil")
	}
	data := make([]IllegalItem, len(*detectResultList))
	for i, r := range *detectResultList {
		if r.MatchReason != "" && c.auditVersion() < 2 {
			return errors.New("panel must support audit rules version 2 before reporting BT match reasons")
		}
		data[i] = IllegalItem{
			ID:      r.RuleID,
			UID:     r.UID,
			EventID: r.EventID, Destination: r.Destination, Action: r.Action, MatchReason: r.MatchReason, Count: r.Count, FirstSeen: r.FirstSeen, LastSeen: r.LastSeen,
		}
	}
	return c.report("/api/node/v1/audit", data)
}

// ParseUserListResponse parse the response for the given node info format
func (c *APIClient) ParseUserListResponse(response *[]UserResponse) (*[]api.UserInfo, error) {
	users := make([]api.UserInfo, 0, len(*response))
	for _, user := range *response {
		if user.ID <= 0 || user.DeviceLimit < 0 {
			return nil, configurationError("RelayPanel users require positive IDs and nonnegative limits")
		}
		limit, err := bytesPerSecond(user.SpeedLimit)
		if err != nil {
			return nil, err
		}
		users = append(users, api.UserInfo{UID: user.ID, UUID: user.UUID, Passwd: user.Passwd,
			SpeedLimit: limit, DeviceLimit: user.DeviceLimit})
	}
	return &users, nil
}

func (c *APIClient) SetContext(ctx context.Context) {
	c.state.mu.Lock()
	defer c.state.mu.Unlock()
	c.state.ctx = ctx
}
func (c *APIClient) requestContext() context.Context {
	if c.requestScope != nil {
		return c.requestScope
	}
	c.state.mu.RLock()
	defer c.state.mu.RUnlock()
	if c.state.ctx != nil {
		return c.state.ctx
	}
	return context.Background()
}
func (c *APIClient) WithContext(ctx context.Context) api.API {
	copy := *c
	copy.requestScope = ctx
	return &copy
}

func (c *APIClient) InvalidateCache() {
	c.state.mu.Lock()
	defer c.state.mu.Unlock()
	clear(c.eTags)
	clear(c.state.snapshots)
}
func (c *APIClient) etag(key string) string {
	c.state.mu.RLock()
	defer c.state.mu.RUnlock()
	return c.eTags[key]
}
func (c *APIClient) setETag(key, value string) {
	c.state.mu.Lock()
	defer c.state.mu.Unlock()
	c.eTags[key] = value
}

func (c *APIClient) auditVersion() int {
	c.state.mu.RLock()
	defer c.state.mu.RUnlock()
	if c.state.auditVersion >= 2 {
		return 2
	}
	return 1
}

// An older in-flight response must not repopulate a cache invalidated by negotiation.
func (c *APIClient) setRulesETag(version int, value string) {
	c.state.mu.Lock()
	defer c.state.mu.Unlock()
	current := 1
	if c.state.auditVersion >= 2 {
		current = 2
	}
	if version == current {
		c.eTags["rules"] = value
	}
}
