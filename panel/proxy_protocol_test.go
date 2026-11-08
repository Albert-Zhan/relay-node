package panel

import (
	"bufio"
	"encoding/binary"
	"encoding/hex"
	"fmt"
	"io"
	"net"
	"net/http"
	"testing"
	"time"

	"github.com/Albert-Zhan/relay-node/app/mydispatcher"
)

func TestHTTPUpgradeProxyProtocolUsesBackendSetting(t *testing.T) {
	echo := echoServer(t)
	port := availablePort(t)
	server, state := panelAPI(t, port)
	state.overrides.Store(map[string]any{"network": "httpupgrade", "path": "/proxy", "host": "example.test"})
	cfg := runtimeConfig(server.URL)
	cfg.NodesConfig[0].ControllerConfig.EnableProxyProtocol = true
	p := New(cfg)
	if err := p.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := p.Close(); err != nil {
			t.Error(err)
		}
	})
	conn, err := net.DialTimeout("tcp", fmt.Sprintf("127.0.0.1:%d", port), time.Second)
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	conn.SetDeadline(time.Now().Add(3 * time.Second))
	_, err = fmt.Fprintf(conn, "PROXY TCP4 198.51.100.9 127.0.0.1 12345 %d\r\nGET /proxy HTTP/1.1\r\nHost: example.test\r\nConnection: Upgrade\r\nUpgrade: websocket\r\n\r\n", port)
	if err != nil {
		t.Fatal(err)
	}
	reader := bufio.NewReader(conn)
	response, err := http.ReadResponse(reader, &http.Request{Method: http.MethodGet})
	if err != nil {
		t.Fatal(err)
	}
	if response.StatusCode != http.StatusSwitchingProtocols {
		t.Fatal(response.Status)
	}
	id, _ := hex.DecodeString("11111111111141118111111111111111")
	header := append([]byte{0}, id...)
	header = append(header, 0, 1)
	header = binary.BigEndian.AppendUint16(header, uint16(echo.Addr().(*net.TCPAddr).Port))
	header = append(header, 1, 127, 0, 0, 1)
	if _, err := conn.Write(append(header, []byte("ping")...)); err != nil {
		t.Fatal(err)
	}
	got := make([]byte, 6)
	if _, err := io.ReadFull(reader, got); err != nil || string(got[2:]) != "ping" {
		t.Fatalf("HTTPUpgrade forwarding failed: %q %v", got, err)
	}
	manager := p.Server.GetFeature(mydispatcher.Type()).(*mydispatcher.DefaultDispatcher)
	online, err := manager.Limiter.GetOnlineDevice(p.controllers[0].Tag)
	if err != nil || len(*online) != 1 || (*online)[0].IP != "198.51.100.9" {
		t.Fatal("PROXY source did not reach admission", online, err)
	}
}
