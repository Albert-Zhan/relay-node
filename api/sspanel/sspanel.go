package sspanel

import (
	"context"
	"encoding/json/v2"
	"errors"
	"fmt"
	"reflect"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/Albert-Zhan/relay-node/api"
	"github.com/Albert-Zhan/relay-node/common/audit"
	"github.com/Albert-Zhan/relay-node/common/egress"
	"github.com/go-resty/resty/v2"
)

// APIClient create a api client to the panel.
type APIClient struct {
	certificateContext context.Context
	state              *clientState
	initErr            error
	client             *resty.Client
	APIHost            string
	NodeID             int
	Key                string
	LocalRuleList      []api.DetectRule
	eTags              map[string]string
}

type clientState struct {
	mu           sync.RWMutex
	ctx          context.Context
	routing      *egress.Bundle
	auditVersion int
}

// New create api instance
func New(apiConfig *api.Config) *APIClient {
	client := resty.New().
		SetJSONMarshaler(func(v any) ([]byte, error) { return json.Marshal(v) }).
		SetJSONUnmarshaler(func(data []byte, v any) error { return json.Unmarshal(data, v) })

	client.SetRetryCount(0) // The controller retries reports; POST delivery may be ambiguous.
	if apiConfig.Timeout > 0 {
		client.SetTimeout(time.Duration(apiConfig.Timeout) * time.Second)
	} else {
		client.SetTimeout(5 * time.Second)
	}

	client.SetBaseURL(apiConfig.APIHost)
	// Create Key for each requests
	client.SetQueryParam("key", apiConfig.Key)
	// Read local rule list
	localRuleList, initErr := api.ReadLocalRules(apiConfig.RuleListPath)
	if len(apiConfig.PanelIPs) > 0 {
		if err := pinPanelTransport(client, apiConfig); err != nil {
			initErr = errors.Join(initErr, err)
			client.OnBeforeRequest(func(*resty.Client, *resty.Request) error { return err })
		}
	}

	return &APIClient{
		initErr:       initErr,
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
	return api.ClientInfo{APIHost: c.APIHost, NodeID: c.NodeID, NodeType: "SSPanel"}
}

// Debug set the client debug for client
func (c *APIClient) Debug() {
	api.EnableHTTPDiagnostics(c.client, c.Describe())
}

func (c *APIClient) parseResponse(res *resty.Response, path string, err error) (*Response, error) {
	if err != nil {
		return nil, fmt.Errorf("panel request failed: %w", err)
	}

	if res.StatusCode() >= 400 {
		return nil, &api.HTTPStatusError{StatusCode: res.StatusCode()}
	}
	response := res.Result().(*Response)

	if response.Ret != 1 {
		if path == "/mod_mu/users" || strings.HasSuffix(path, "/info") {
			switch response.Msg {
			case "Node not found.", "Node is not enabled.", "Node out of bandwidth.":
				return nil, &api.NodeUnavailableError{Reason: "SSPanel node is missing, disabled or out of bandwidth"}
			}
		}
		return nil, &api.ResponseCodeError{Code: int(response.Ret)}
	}
	return response, nil
}

// GetNodeInfo will pull NodeInfo Config from ssPanel
func (c *APIClient) GetNodeInfo() (nodeInfo *api.NodeInfo, err error) {
	defer func() { err = api.WrapPanelError(err, c.NodeID, "fetch_node") }()
	if c.initErr != nil {
		return nil, c.initErr
	}
	path := fmt.Sprintf("/mod_mu/nodes/%d/info", c.NodeID)
	res, err := c.request().
		SetResult(&Response{}).
		SetHeader("If-None-Match", c.etag("node")).
		ForceContentType("application/json").
		Get(path)
	// Etag identifier for a specific version of a resource. StatusCode = 304 means no changed
	if err != nil {
		return nil, fmt.Errorf("panel request failed: %w", err)
	}
	if res.StatusCode() == 304 {
		return nil, errors.New(api.NodeNotModified)
	}

	defer func() {
		if err == nil {
			c.setETag("node", res.Header().Get("ETag"))
		}
	}()

	response, err := c.parseResponse(res, path, err)
	if err != nil {
		return nil, err
	}

	nodeInfoResponse := new(NodeInfoResponse)

	if err := json.Unmarshal(response.Data, nodeInfoResponse); err != nil {
		return nil, fmt.Errorf("decode %s: %w", reflect.TypeOf(nodeInfoResponse), err)
	}

	nodeInfo, err = c.ParseSSPanelNodeInfo(nodeInfoResponse)
	if err != nil {
		return nil, err
	}
	c.state.mu.Lock()
	if c.state.auditVersion != nodeInfo.AuditRulesVersion {
		delete(c.eTags, "rules")
		c.state.auditVersion = nodeInfo.AuditRulesVersion
	}
	c.state.mu.Unlock()

	return nodeInfo, nil
}

// GetUserList will pull user form ssPanel
func (c *APIClient) GetUserList() (UserList *[]api.UserInfo, err error) {
	defer func() { err = api.WrapPanelError(err, c.NodeID, "fetch_users") }()
	if c.initErr != nil {
		return nil, c.initErr
	}
	path := "/mod_mu/users"
	res, err := c.request().
		SetQueryParam("node_id", strconv.Itoa(c.NodeID)).
		SetHeader("If-None-Match", c.etag("users")).
		SetResult(&Response{}).
		ForceContentType("application/json").
		Get(path)
	// Etag identifier for a specific version of a resource. StatusCode = 304 means no changed
	if err != nil {
		return nil, fmt.Errorf("panel request failed: %w", err)
	}
	if res.StatusCode() == 304 {
		return nil, errors.New(api.UserNotModified)
	}

	defer func() {
		if err == nil {
			c.setETag("users", res.Header().Get("ETag"))
		}
	}()

	response, err := c.parseResponse(res, path, err)
	if err != nil {
		return nil, err
	}

	userListResponse := new([]UserResponse)

	if err := api.DecodeUserArray(response.Data, userListResponse); err != nil {
		return nil, fmt.Errorf("decode %s: %w", reflect.TypeOf(userListResponse), err)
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

	data := make([]OnlineUser, len(*onlineUserList))
	for i, user := range *onlineUserList {
		data[i] = OnlineUser{UID: user.UID, IP: user.IP}
	}

	postData := &PostData{Data: data}
	path := "/mod_mu/users/aliveip"
	res, err := c.request().
		SetQueryParam("node_id", strconv.Itoa(c.NodeID)).
		SetBody(postData).
		SetResult(&Response{}).
		ForceContentType("application/json").
		Post(path)

	_, err = c.parseResponse(res, path, err)
	if err != nil {
		return err
	}

	return nil
}

// ReportUserTraffic reports the user traffic
func (c *APIClient) ReportUserTraffic(userTraffic *[]api.UserTraffic) (err error) {
	defer func() { err = api.WrapPanelError(err, c.NodeID, "report_traffic") }()

	data := make([]UserTraffic, len(*userTraffic))
	for i, traffic := range *userTraffic {
		data[i] = UserTraffic{
			UID:      traffic.UID,
			Upload:   traffic.Upload,
			Download: traffic.Download}
	}
	postData := &PostData{Data: data}
	path := "/mod_mu/users/traffic"
	res, err := c.request().
		SetQueryParam("node_id", strconv.Itoa(c.NodeID)).
		SetBody(postData).
		SetResult(&Response{}).
		ForceContentType("application/json").
		Post(path)
	_, err = c.parseResponse(res, path, err)
	if err != nil {
		return err
	}

	return nil
}

// GetNodeRule will pull the audit rule form ssPanel
func (c *APIClient) GetNodeRule() (result *[]api.DetectRule, err error) {
	defer func() { err = api.WrapPanelError(err, c.NodeID, "fetch_rules") }()
	if c.initErr != nil {
		return nil, c.initErr
	}
	ruleList := append([]api.DetectRule{}, c.LocalRuleList...)
	auditVersion := c.auditVersion()
	path := "/mod_mu/func/detect_rules"
	res, err := c.request().
		SetResult(&Response{}).
		SetHeader("If-None-Match", c.etag("rules")).
		SetQueryParam("node_id", strconv.Itoa(c.NodeID)).
		SetQueryParam("audit_version", strconv.Itoa(auditVersion)).
		ForceContentType("application/json").
		Get(path)

	// Etag identifier for a specific version of a resource. StatusCode = 304 means no changed
	if err != nil {
		return nil, fmt.Errorf("panel request failed: %w", err)
	}
	if res.StatusCode() == 304 {
		return nil, errors.New(api.RuleNotModified)
	}

	defer func() {
		if err == nil {
			c.setRulesETag(auditVersion, res.Header().Get("ETag"))
		}
	}()

	response, err := c.parseResponse(res, path, err)
	if err != nil {
		return nil, err
	}

	ruleListResponse := new([]RuleItem)

	if err := json.Unmarshal(response.Data, ruleListResponse); err != nil {
		return nil, fmt.Errorf("decode %s: %w", reflect.TypeOf(ruleListResponse), err)
	}

	if len(*ruleListResponse)+len(ruleList) > audit.MaxRules {
		return nil, fmt.Errorf("too many audit rules")
	}
	for _, r := range *ruleListResponse {
		if r.ID <= 0 {
			return nil, fmt.Errorf("invalid panel rule ID")
		}
		if r.MatchType != "" {
			if r.MatchType == "protocol" && auditVersion < 2 {
				return nil, fmt.Errorf("protocol rules require audit version 2")
			}
			matcher, e := audit.Compile(r.MatchType, r.Value, r.Action)
			if e != nil {
				return nil, fmt.Errorf("invalid panel rule %d: %w", r.ID, e)
			}
			ruleList = append(ruleList, api.DetectRule{ID: r.ID, Matcher: matcher, Action: r.Action})
			continue
		}
		if r.Type != nil && *r.Type != 1 {
			return nil, fmt.Errorf("panel rule %d uses unsupported payload/hex type", r.ID)
		}
		if strings.TrimSpace(r.Content) == "" || len(r.Content) > audit.MaxValue {
			return nil, fmt.Errorf("invalid empty or oversized panel rule %d", r.ID)
		}
		pattern, err := regexp.Compile(r.Content)
		if err != nil {
			return nil, fmt.Errorf("invalid panel rule: %w", err)
		}
		ruleList = append(ruleList, api.DetectRule{
			ID:      r.ID,
			Pattern: pattern,
		})
	}
	return &ruleList, nil
}

// ReportIllegal reports the user illegal behaviors
func (c *APIClient) ReportIllegal(detectResultList *[]api.DetectResult) (err error) {
	defer func() { err = api.WrapPanelError(err, c.NodeID, "report_detection") }()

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
	postData := &PostData{Data: data}
	path := "/mod_mu/users/detectlog"
	res, err := c.request().
		SetQueryParam("node_id", strconv.Itoa(c.NodeID)).
		SetBody(postData).
		SetResult(&Response{}).
		ForceContentType("application/json").
		Post(path)
	_, err = c.parseResponse(res, path, err)
	if err != nil {
		return err
	}
	return nil
}

// ParseUserListResponse parse the response for the given node info format
func (c *APIClient) ParseUserListResponse(response *[]UserResponse) (*[]api.UserInfo, error) {
	users := make([]api.UserInfo, 0, len(*response))
	for _, user := range *response {
		if user.ID <= 0 || user.SpeedLimit < 0 || user.DeviceLimit < 0 {
			return nil, configurationError("SSPanel users require positive IDs and nonnegative limits")
		}
		users = append(users, api.UserInfo{UID: user.ID, UUID: user.UUID, Passwd: user.Passwd,
			SpeedLimit: uint64(user.SpeedLimit * 1000000 / 8), DeviceLimit: user.DeviceLimit})
	}
	return &users, nil
}

func (c *APIClient) SetContext(ctx context.Context) {
	c.state.mu.Lock()
	defer c.state.mu.Unlock()
	c.state.ctx = ctx
}
func (c *APIClient) requestContext() context.Context {
	if c.certificateContext != nil {
		return c.certificateContext
	}
	c.state.mu.RLock()
	defer c.state.mu.RUnlock()
	if c.state.ctx != nil {
		return c.state.ctx
	}
	return context.Background()
}
func (c *APIClient) request() *resty.Request { return c.client.R().SetContext(c.requestContext()) }
func (c *APIClient) WithContext(ctx context.Context) api.API {
	copy := *c
	copy.certificateContext = ctx
	return &copy
}

func (c *APIClient) InvalidateCache() {
	c.state.mu.Lock()
	defer c.state.mu.Unlock()
	clear(c.eTags)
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
