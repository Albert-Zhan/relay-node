package relaypanel

import (
	"context"
	"errors"
	"math/rand/v2"
	"net/http"
	"time"

	"github.com/Albert-Zhan/relay-node/api"
	"github.com/gorilla/websocket"
)

type Assignment struct {
	Telemetry int                   `json:"telemetry_version,omitempty"`
	MachineID int                   `json:"machine_id"`
	NodeIDs   []int                 `json:"node_ids"`
	Limits    *api.ConnectionLimits `json:"limits"`
}

func (c *APIClient) Discover(ctx context.Context) (Assignment, error) {
	var result struct {
		OK   bool       `json:"ok"`
		Data Assignment `json:"data"`
	}
	client := *c
	client.requestScope = ctx
	err := client.requestJSON(http.MethodGet, "/api/node/v1/machine", nil, &result)
	if err != nil {
		return Assignment{}, err
	}
	a := result.Data
	invalid := errors.New("invalid machine assignment")
	if !result.OK || c.MachineID <= 0 || a.MachineID != c.MachineID || a.NodeIDs == nil || len(a.NodeIDs) > 256 || a.Limits == nil || a.Limits.Validate() != nil {
		return Assignment{}, invalid
	}
	seen := make(map[int]bool, len(a.NodeIDs))
	for _, id := range a.NodeIDs {
		if id <= 0 || seen[id] {
			return Assignment{}, invalid
		}
		seen[id] = true
	}
	if c.link != nil {
		c.link.telemetry.Store(a.Telemetry == 1)
	}
	return a, nil
}

type Hint struct {
	Node     int
	Resource string
}

// Watch owns the socket. Only the normal configuration worker applies changes.
func (c *APIClient) Watch(ctx context.Context, wake func(Hint)) {
	if c.link == nil || c.MachineID <= 0 || c.NodeID != 0 {
		return
	}
	delay := time.Second
	for ctx.Err() == nil {
		started := time.Now()
		c.listen(ctx, wake)
		if time.Since(started) > time.Minute {
			delay = time.Second
		}
		select {
		case <-ctx.Done():
			return
		case <-time.After(delay + rand.N(delay/2)):
		}
		delay = min(time.Minute, delay*2)
	}
}
func (c *APIClient) listen(ctx context.Context, wake func(Hint)) {
	req, err := c.newRequest(ctx, http.MethodGet, "/api/node/v1/events", nil, nil)
	if err != nil {
		return
	}
	if req.URL.Scheme == "https" {
		req.URL.Scheme = "wss"
	} else {
		req.URL.Scheme = "ws"
	}
	req.Header.Set("X-Relay-Refresh", "scoped-v1")
	dialer := websocket.Dialer{Subprotocols: []string{controlProtocol}, HandshakeTimeout: 5 * time.Second, Proxy: http.ProxyFromEnvironment}
	// Use the grant-bound dialer for both ws and wss, including reconnects.
	if transport, ok := c.client.Transport.(*http.Transport); ok {
		dialer.Proxy = nil
		dialer.NetDialContext = transport.DialContext
		dialer.TLSClientConfig = transport.TLSClientConfig
	}
	ws, resp, err := dialer.DialContext(ctx, req.URL.String(), req.Header)
	if resp != nil && resp.Body != nil {
		resp.Body.Close()
	}
	if err != nil {
		return
	}
	defer ws.Close()
	stop := context.AfterFunc(ctx, func() { ws.Close() })
	defer stop()
	ws.SetReadLimit(128)
	ws.SetReadDeadline(time.Now().Add(time.Minute))
	pong := ws.PingHandler()
	ws.SetPingHandler(func(data string) error { ws.SetReadDeadline(time.Now().Add(time.Minute)); return pong(data) })
	if ws.Subprotocol() == controlProtocol {
		ws.SetReadLimit(maxControlFrame)
		session := &controlSession{ws: ws, done: make(chan struct{}), write: make(chan struct{}, 1), pending: make(map[uint64]chan controlAck)}
		c.link.active.Store(session)
		defer func() {
			c.link.active.CompareAndSwap(session, nil)
			close(session.done)
			if ctx.Err() == nil {
				wake(Hint{})
			}
		}()
		wake(Hint{})
		session.read(wake)
		return
	}
	wake(Hint{})
	for {
		typ, msg, err := ws.ReadMessage()
		if err != nil || typ != websocket.TextMessage || string(msg) != "refresh" {
			return
		}
		wake(Hint{})
	}
}

type MachineStatus struct {
	Ready    int      `json:"ready"`
	Expected int      `json:"expected"`
	Active   int      `json:"active"`
	UDP      int      `json:"udp"`
	Push     bool     `json:"push"`
	Redis    string   `json:"redis"`
	Queue    *int64   `json:"queued"`
	CPU      *float64 `json:"cpu"`
	RSS      *uint64  `json:"rss"`
	Memory   *uint64  `json:"memory"`
	Total    *uint64  `json:"total"`
	Rx       *uint64  `json:"rx_bps"`
	Tx       *uint64  `json:"tx_bps"`
}

func (c *APIClient) ReportMachine(ctx context.Context, status MachineStatus) error {
	if c.link == nil || !c.link.telemetry.Load() {
		return nil
	}
	status.Push = c.link.active.Load() != nil
	client := *c
	client.requestScope = ctx
	var ack struct {
		OK bool `json:"ok"`
	}
	if err := client.requestJSON(http.MethodPost, "/api/node/v1/machine/status", status, &ack); err != nil {
		return err
	}
	if !ack.OK {
		return errors.New("missing machine status acknowledgement")
	}
	return nil
}
