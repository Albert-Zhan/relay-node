package api_test

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/Albert-Zhan/relay-node/api"
	"github.com/Albert-Zhan/relay-node/api/sspanel"
)

func TestAdaptersRejectHTTP400(t *testing.T) {
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(400)
		w.Write([]byte(`{"ret":1,"code":0,"statusCode":0,"data":{}}`))
	}))
	defer s.Close()
	cfg := &api.Config{APIHost: s.URL, NodeID: 1, Key: "test"}
	clients := map[string]api.API{
		"sspanel": sspanel.New(cfg),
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
			cfg := &api.Config{APIHost: s.URL, NodeID: 1, Key: "test"}
			clients := map[string]api.API{"sspanel": sspanel.New(cfg)}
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
