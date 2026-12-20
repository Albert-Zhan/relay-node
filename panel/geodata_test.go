package panel

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json/v2"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/Albert-Zhan/relay-node/api"
	"github.com/Albert-Zhan/relay-node/common/egress"
	"github.com/xtls/xray-core/common/geodata"
	"google.golang.org/protobuf/proto"
)

func TestManagedGeoCandidateDoesNotSwitchLiveRouting(t *testing.T) {
	root := t.TempDir()
	t.Setenv("XRAY_LOCATION_ASSET", root)
	data, err := proto.Marshal(&geodata.GeoSiteList{Entry: []*geodata.GeoSite{{Code: "NETFLIX", Domain: []*geodata.Domain{{Type: geodata.Domain_Domain, Value: "example.com"}}}}})
	if err != nil {
		t.Fatal(err)
	}
	sum := sha256.Sum256(data)
	sha := hex.EncodeToString(sum[:])
	live := egress.Config{Version: egress.Version, FailurePolicy: "block", Outbounds: []egress.Outbound{}, Rules: []egress.Rule{}}
	candidate := egress.Config{Version: 1, Enabled: true, FailurePolicy: "block", Outbounds: []egress.Outbound{}, Rules: []egress.Rule{{MatchType: "geosite", Value: "netflix", Network: "tcp,udp"}}, Geosite: &egress.Asset{SHA256: sha, Managed: true}}
	port := availablePort(t)
	var prepared atomic.Int32
	var mu sync.Mutex
	var receipts []egress.GeoPreparation
	var last api.RuntimeStatus
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/node/v1/nodes/1/info":
			json.MarshalWrite(w, map[string]any{"ok": true, "data": map[string]any{"sort": 11, "custom_config": map[string]any{"offset_port_node": port, "network": "tcp", "enable_vless": true}, "extensions": map[string]any{"relay_node": map[string]any{"version": 1, "routing_version": 1, "geodata_version": 1, "status_version": 1}}}})
		case "/api/node/v1/users":
			json.MarshalWrite(w, map[string]any{"ok": true, "data": []any{map[string]any{"id": 1, "uuid": testUUID}}})
		case "/api/node/v1/routing":
			json.MarshalWrite(w, egress.Bundle{Revision: live.Revision(), Config: live})
		case "/api/node/v1/geodata/candidate":
			json.MarshalWrite(w, map[string]any{"candidate": egress.GeoCandidate{DeploymentID: 7, Revision: candidate.Revision(), ExpiresAt: time.Now().Add(2 * time.Minute).Unix(), Config: candidate}})
		case "/api/node/v1/geodata/assets/" + sha:
			if r.Header.Get("Authorization") != "Bearer "+testMachineToken || r.URL.RawQuery != "" {
				t.Error("asset credential scope violated")
			}
			w.Write(data)
		case "/api/node/v1/geodata/prepared":
			var receipt egress.GeoPreparation
			if err := json.UnmarshalRead(r.Body, &receipt); err != nil {
				t.Error(err)
			}
			mu.Lock()
			receipts = append(receipts, receipt)
			mu.Unlock()
			if prepared.Add(1) == 1 {
				w.WriteHeader(503)
				return
			}
			json.MarshalWrite(w, map[string]any{"ok": true, "deployment_id": receipt.DeploymentID})
		case "/api/node/v1/status":
			mu.Lock()
			json.UnmarshalRead(r.Body, &last)
			mu.Unlock()
			json.MarshalWrite(w, map[string]any{"ok": true})
		case "/api/node/v1/probe-jobs":
			json.MarshalWrite(w, map[string]any{"items": []any{}})
		default:
			json.MarshalWrite(w, map[string]any{"ok": true, "data": []any{}})
		}
	}))
	defer server.Close()
	cfg := fixtureConfig(t, server)
	cfg.Machine.ControllerConfig.UpdatePeriodic = 1
	p := New(cfg)
	if err := p.Start(); err != nil {
		t.Fatal(err)
	}
	defer p.Close()
	deadline := time.Now().Add(35 * time.Second)
	for prepared.Load() < 2 && time.Now().Before(deadline) {
		time.Sleep(50 * time.Millisecond)
	}
	if prepared.Load() < 2 {
		t.Fatal("ambiguous preparation acknowledgement was not retried")
	}
	mu.Lock()
	if len(receipts) < 2 || receipts[0] != receipts[1] || receipts[0].Error != "" {
		t.Error("preparation retry content changed", receipts)
	}
	status := last
	mu.Unlock()
	if status.GeodataVersion != 1 || status.AppliedRoutingRevision != live.Revision() || !status.ListenerReady {
		t.Fatal("candidate changed active revision", status)
	}
	if _, err := os.Stat(filepath.Join(root, "egress-assets", sha+".dat")); err != nil {
		t.Fatal("candidate not downloaded", err)
	}
	echo := echoServer(t)
	conn, err := dialVLESS(t, port, echo.Addr().(*net.TCPAddr).Port)
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	conn.SetDeadline(time.Now().Add(2 * time.Second))
	if _, err := io.WriteString(conn, "live"); err != nil {
		t.Fatal(err)
	}
	if _, err := io.ReadFull(conn, make([]byte, 4)); err != nil {
		t.Fatal("preparation interrupted forwarding", err)
	}
}

func TestOnlinePreflightChecksStorageWithoutListener(t *testing.T) {
	root := t.TempDir()
	t.Setenv("XRAY_LOCATION_ASSET", root)
	// Keep the advertised port bound for the whole check. An attempted
	// business bind would fail even if preflight closed it before returning.
	server, state := panelAPI(t, 0)
	state.port.Store(int32(server.Listener.Addr().(*net.TCPAddr).Port))
	cfg := fixtureConfig(t, server)
	cfg.StateDir = filepath.Join(root, "state")
	cfg.TrafficQueueLimitMiB = 16
	cfg.AuditQueueLimitMiB = 16
	if err := New(cfg).Preflight(); err != nil {
		t.Fatal(err)
	}
	if info, err := os.Stat(filepath.Join(cfg.StateDir, "traffic.db")); err != nil {
		t.Fatal(err)
	} else if !info.Mode().IsRegular() || info.Size() == 0 {
		t.Fatal("preflight did not initialize the traffic database")
	}
}
