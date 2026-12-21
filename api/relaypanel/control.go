package relaypanel

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json/jsontext"
	"encoding/json/v2"
	"io"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/gorilla/websocket"
)

const controlProtocol = "relay.control.v1"
const maxControlFrame = 256 << 10

type controlRequest struct {
	Version int            `json:"v"`
	ID      uint64         `json:"id"`
	Type    string         `json:"type"`
	Node    int            `json:"node_id"`
	Base    string         `json:"base_revision,omitempty"`
	Audit   int            `json:"audit_version,omitempty"`
	Body    jsontext.Value `json:"body,omitempty"`
}
type controlAck struct {
	Resource string                    `json:"resource,omitempty"`
	Version  int                       `json:"v"`
	ID       uint64                    `json:"id"`
	Type     string                    `json:"type"`
	Node     int                       `json:"node_id"`
	Status   int                       `json:"status"`
	Base     string                    `json:"base_revision,omitempty"`
	Revision string                    `json:"revision,omitempty"`
	Body     jsontext.Value            `json:"body,omitempty"`
	Patch    map[string]jsontext.Value `json:"patch,omitempty"`
	Remove   []string                  `json:"remove,omitempty"`
}

// ControlLink is shared only by the discovery client and its assigned nodes.
// Each node keeps separate credentials, revision baselines and request scopes.
type ControlLink struct {
	active    atomic.Pointer[controlSession]
	telemetry atomic.Bool
}

// UseControl binds a client before its workers start. Nil selects REST only.
func (c *APIClient) UseControl(link *ControlLink) { c.link = link }

type controlSession struct {
	ws      *websocket.Conn
	done    chan struct{}
	write   chan struct{}
	seq     uint64
	mu      sync.Mutex
	pending map[uint64]chan controlAck
	retryAt time.Time
}

func (s *controlSession) read(wake func(Hint)) {
	for {
		typ, raw, err := s.ws.ReadMessage()
		if err != nil || typ != websocket.TextMessage {
			return
		}
		var a controlAck
		if json.Unmarshal(raw, &a, json.RejectUnknownMembers(true)) != nil || a.Version != 1 {
			return
		}
		if a.Type == "refresh" && a.ID == 0 {
			wake(Hint{Node: a.Node, Resource: a.Resource})
			continue
		}
		s.mu.Lock()
		reply := s.pending[a.ID]
		delete(s.pending, a.ID)
		s.mu.Unlock()
		if reply != nil {
			reply <- a
		}
	}
}

func (s *controlSession) call(ctx context.Context, q controlRequest) (controlAck, bool) {
	select {
	case s.write <- struct{}{}:
	case <-s.done:
		return controlAck{}, false
	case <-ctx.Done():
		return controlAck{}, false
	}
	// A stalled peer can still answer pings. Briefly let REST handle the
	// whole machine instead of exhausting every worker's ACK budget.
	s.mu.Lock()
	busy := len(s.pending) >= 8 || time.Now().Before(s.retryAt)
	s.mu.Unlock()
	if busy || ctx.Err() != nil {
		<-s.write
		return controlAck{}, false
	}
	s.seq++
	q.ID = s.seq
	raw, err := json.Marshal(q)
	s.mu.Lock()
	if err != nil || len(raw) > maxControlFrame || ctx.Err() != nil {
		s.mu.Unlock()
		<-s.write
		return controlAck{}, false
	}
	reply := make(chan controlAck, 1)
	s.pending[q.ID] = reply
	s.mu.Unlock()
	defer func() { s.mu.Lock(); delete(s.pending, q.ID); s.mu.Unlock() }()
	deadline, _ := ctx.Deadline()
	s.ws.SetWriteDeadline(deadline)
	err = s.ws.WriteMessage(websocket.TextMessage, raw)
	<-s.write
	if err != nil {
		s.ws.Close()
		return controlAck{}, false
	}
	select {
	case a := <-reply:
		return a, a.Type == q.Type && a.Node == q.Node && a.Base == q.Base
	case <-s.done:
	case <-ctx.Done():
		if ctx.Err() == context.DeadlineExceeded {
			s.mu.Lock()
			s.retryAt = time.Now().Add(15 * time.Second)
			s.mu.Unlock()
		}
	}
	return controlAck{}, false
}

func controlKind(r *http.Request) string {
	const prefix = "/api/node/v1/"
	path := strings.TrimPrefix(r.URL.Path, prefix)
	if r.Method == http.MethodGet {
		switch path {
		case "machine", "users", "rules", "routing":
			return path
		}
		if strings.HasPrefix(path, "nodes/") && strings.HasSuffix(path, "/info") {
			return "info"
		}
	}
	if r.Method == http.MethodPost && (path == "online" || path == "status") {
		return path
	}
	return ""
}

type controlSnapshot struct {
	tag  string
	data jsontext.Value
}

func (c *APIClient) remember(path, tag string, data jsontext.Value) {
	c.state.mu.Lock()
	defer c.state.mu.Unlock()
	if c.link == nil || len(data) > maxControlFrame || len(tag) != 66 {
		delete(c.state.snapshots, path)
		return
	}
	if c.state.snapshots == nil {
		c.state.snapshots = map[string]controlSnapshot{}
	}
	c.state.snapshots[path] = controlSnapshot{tag, data}
}

// A nil response means retry through REST. Reads with an inconsistent
// baseline must bypass conditional requests to obtain a complete snapshot.
func (c *APIClient) tryControl(r *http.Request, body []byte) *http.Response {
	if c.link == nil {
		return nil
	}
	s := c.link.active.Load()
	if s == nil {
		return nil
	}
	kind := controlKind(r)
	if kind == "" {
		return nil
	}
	path := r.URL.Path
	tag := r.Header.Get("If-None-Match")
	c.state.mu.RLock()
	checked, snapshot := c.state.checked[path], c.state.snapshots[path]
	c.state.mu.RUnlock()
	if r.Method == http.MethodGet && time.Since(checked) >= 5*time.Minute {
		return nil
	}
	delta := kind == "info" || kind == "users"
	if delta && (tag == "" || snapshot.tag != tag) {
		return nil
	}
	q := controlRequest{Version: 1, Type: kind, Node: c.NodeID, Base: strings.Trim(tag, `"`), Body: body}
	if kind == "rules" {
		q.Audit, _ = strconv.Atoi(r.URL.Query().Get("audit_version"))
	}
	// Leave room in short status/online budgets for a REST retry.
	budget := min(2*time.Second, c.client.Timeout/2)
	if deadline, ok := r.Context().Deadline(); ok {
		budget = min(budget, time.Until(deadline)/2)
	}
	if budget <= 0 {
		return nil
	}
	ctx, cancel := context.WithTimeout(r.Context(), budget)
	defer cancel()
	a, ok := s.call(ctx, q)
	if !ok || a.Status == 409 || a.Status == 413 || a.Status >= 500 {
		if delta && (a.Status == 409 || a.ID != 0 && !ok) {
			r.Header.Del("If-None-Match")
		}
		return nil
	}
	h := http.Header{}
	if a.Revision != "" {
		h.Set("ETag", `"`+a.Revision+`"`)
	}
	switch a.Status {
	case 304:
		if tag == "" || h.Get("ETag") != tag {
			r.Header.Del("If-None-Match")
			return nil
		}
	case 200:
		if delta {
			raw, valid := snapshot.merge(a)
			if !valid {
				r.Header.Del("If-None-Match")
				return nil
			}
			a.Body = raw
		}
		if len(a.Body) == 0 {
			return nil
		}
		if r.Method == http.MethodPost {
			var ack struct {
				OK bool `json:"ok"`
			}
			if json.Unmarshal(a.Body, &ack) != nil || !ack.OK {
				return nil
			}
		}
	case 400, 401, 403, 404, 422:
		// Explicit authorization and validation failures are authoritative.
	default:
		return nil
	}
	return &http.Response{StatusCode: a.Status, Header: h, Body: io.NopCloser(bytes.NewReader(a.Body))}
}

func (b controlSnapshot) merge(a controlAck) ([]byte, bool) {
	if len(a.Body) != 0 || b.tag != `"`+a.Base+`"` || a.Revision == "" || a.Revision == a.Base {
		return nil, false
	}
	fields := map[string]jsontext.Value{}
	users := a.Type == "users"
	if users {
		var rows []jsontext.Value
		if json.Unmarshal(b.data, &rows) != nil {
			return nil, false
		}
		for _, row := range rows {
			var u struct {
				ID int `json:"id"`
			}
			if json.Unmarshal(row, &u) != nil || u.ID <= 0 {
				return nil, false
			}
			fields[strconv.Itoa(u.ID)] = row
		}
	} else if json.Unmarshal(b.data, &fields) != nil || fields == nil {
		return nil, false
	}
	for _, k := range a.Remove {
		if _, ok := fields[k]; !ok || a.Patch[k] != nil {
			return nil, false
		}
		delete(fields, k)
	}
	for k, v := range a.Patch {
		fields[k] = v
	}
	var data any = fields
	if users {
		ids := make([]int, 0, len(fields))
		for k, row := range fields {
			var u struct {
				ID int `json:"id"`
			}
			if json.Unmarshal(row, &u) != nil || u.ID <= 0 || strconv.Itoa(u.ID) != k {
				return nil, false
			}
			ids = append(ids, u.ID)
		}
		slices.Sort(ids)
		rows := make([]jsontext.Value, 0, len(ids))
		for _, id := range ids {
			rows = append(rows, fields[strconv.Itoa(id)])
		}
		data = rows
	}
	raw, err := json.Marshal(data, json.Deterministic(true))
	sum := sha256.Sum256(raw)
	if err != nil || len(raw) > maxControlFrame || hex.EncodeToString(sum[:]) != a.Revision {
		return nil, false
	}
	return append(append([]byte(`{"ok":true,"data":`), raw...), '}'), true
}
