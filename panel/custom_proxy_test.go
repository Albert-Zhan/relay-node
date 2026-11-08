package panel

import (
	"fmt"
	"io"
	"net"
	"os"
	"path/filepath"
	"strconv"
	"testing"
	"time"
)

func TestCustomInboundAndOutboundProxyChain(t *testing.T) {
	echo := echoServer(t)
	port := availablePort(t)
	server, _ := panelAPI(t, port)
	cfg := runtimeConfig(server.URL)
	socksPort := availablePort(t)
	forwardPort := availablePort(t)
	dir := t.TempDir()
	cfg.InboundConfigPath = filepath.Join(dir, "inbound.json")
	cfg.OutboundConfigPath = filepath.Join(dir, "outbound.json")
	cfg.RouteConfigPath = filepath.Join(dir, "route.json")
	files := map[string]string{
		cfg.InboundConfigPath: fmt.Sprintf(`[
			{"tag":"custom-socks","listen":"127.0.0.1","port":%d,"protocol":"socks","settings":{"auth":"noauth","udp":false}},
			{"tag":"custom-forward","listen":"127.0.0.1","port":%d,"protocol":"dokodemo-door","settings":{"address":"127.0.0.1","port":%d,"network":"tcp"}}
		]`, socksPort, forwardPort, echo.Addr().(*net.TCPAddr).Port),
		cfg.OutboundConfigPath: fmt.Sprintf(`[
			{"tag":"custom-hop","protocol":"socks","settings":{"servers":[{"address":"127.0.0.1","port":%d}]}},
			{"tag":"custom-direct","protocol":"freedom","settings":{"finalRules":[{"action":"allow","ip":["127.0.0.1/32"]}]}}
		]`, socksPort),
		cfg.RouteConfigPath: `{"rules":[
			{"type":"field","inboundTag":["custom-forward"],"outboundTag":"custom-hop"},
			{"type":"field","inboundTag":["custom-socks"],"outboundTag":"custom-direct"}
		]}`,
	}
	for path, content := range files {
		if err := os.WriteFile(path, []byte(content), 0600); err != nil {
			t.Fatal(err)
		}
	}
	p := New(cfg)
	if err := p.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := p.Close(); err != nil {
			t.Error(err)
		}
	})
	conn, err := net.DialTimeout("tcp", net.JoinHostPort("127.0.0.1", strconv.Itoa(forwardPort)), time.Second)
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	conn.SetDeadline(time.Now().Add(3 * time.Second))
	const payload = "custom proxy chain"
	if _, err := io.WriteString(conn, payload); err != nil {
		t.Fatal(err)
	}
	response := make([]byte, len(payload))
	if _, err := io.ReadFull(conn, response); err != nil || string(response) != payload {
		t.Fatalf("custom proxy forwarding failed: %q %v", response, err)
	}
}
