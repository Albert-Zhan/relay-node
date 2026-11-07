package api_test

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/XrayR-project/XrayR/api"
	"github.com/XrayR-project/XrayR/api/bunpanel"
	"github.com/XrayR-project/XrayR/api/gov2panel"
	"github.com/XrayR-project/XrayR/api/newV2board"
	"github.com/XrayR-project/XrayR/api/pmpanel"
	"github.com/XrayR-project/XrayR/api/proxypanel"
	"github.com/XrayR-project/XrayR/api/sspanel"
	"github.com/XrayR-project/XrayR/api/v2raysocks"
)

func TestAdaptersRejectHTTP400(t *testing.T) {
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(400)
		w.Write([]byte(`{"ret":1,"code":0,"statusCode":0,"data":{}}`))
	}))
	defer s.Close()
	cfg := &api.Config{APIHost: s.URL, NodeID: 1, NodeType: "V2ray", Key: "test"}
	clients := map[string]api.API{
		"sspanel": sspanel.New(cfg), "pmpanel": pmpanel.New(cfg), "proxypanel": proxypanel.New(cfg),
		"bunpanel": bunpanel.New(cfg), "v2board": newV2board.New(cfg), "gov2panel": gov2panel.New(cfg), "v2raysocks": v2raysocks.New(cfg),
	}
	for name, client := range clients {
		t.Run(name, func(t *testing.T) {
			_, err := client.GetNodeInfo()
			if err == nil || !strings.Contains(err.Error(), "400") {
				t.Fatalf("HTTP 400 was not reported: %v", err)
			}
		})
	}
}

func TestAdaptersRejectNullUsers(t *testing.T) {
	for _, raw := range []string{"null", "[null]", "[]"} {
		t.Run(raw, func(t *testing.T) {
			s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				w.Header().Set("Content-Type", "application/json")
				if strings.Contains(r.URL.Path, "/api/server/") {
					fmt.Fprintf(w, `{"code":0,"data":{"users":%s}}`, raw)
					return
				}
				ret := 1
				if r.URL.Path == "/api/users" {
					ret = 200
				}
				fmt.Fprintf(w, `{"ret":%d,"status":"success","statusCode":200,"data":%s,"datas":%s,"users":%s}`, ret, raw, raw, raw)
			}))
			defer s.Close()
			cfg := &api.Config{APIHost: s.URL, NodeID: 1, NodeType: "V2ray", Key: "test"}
			clients := map[string]api.API{"sspanel": sspanel.New(cfg), "pmpanel": pmpanel.New(cfg), "proxypanel": proxypanel.New(cfg), "bunpanel": bunpanel.New(cfg), "v2board": newV2board.New(cfg), "gov2panel": gov2panel.New(cfg), "v2raysocks": v2raysocks.New(cfg)}
			for name, client := range clients {
				t.Run(name, func(t *testing.T) {
					users, err := client.GetUserList()
					if raw == "[]" {
						if err != nil || users == nil || len(*users) != 0 {
							t.Fatalf("valid empty array: %v", err)
						}
					} else if err == nil {
						t.Fatal("null users accepted")
					}
				})
			}
		})
	}
}
