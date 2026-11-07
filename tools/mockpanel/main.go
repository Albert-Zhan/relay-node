// Command mockpanel provides the minimum NewV2board-compatible API required
// to run XrayR locally without installing a real panel.
package main

import (
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"log"
	"net/http"
	"os"
	"strconv"
	"time"
)

const (
	nodeETag = `"dev-node-v1"`
	userETag = `"dev-users-v1"`
)

type mockPanel struct {
	logger *log.Logger
	token  string
	nodeID int
}

func main() {
	listen := flag.String("listen", "127.0.0.1:9897", "HTTP listen address")
	token := flag.String("token", "dev-token", "expected API token")
	nodeID := flag.Int("node-id", 1, "expected node ID")
	flag.Parse()

	panel := &mockPanel{
		logger: log.New(os.Stdout, "[mockpanel] ", log.LstdFlags|log.Lmicroseconds),
		token:  *token,
		nodeID: *nodeID,
	}

	mux := http.NewServeMux()
	mux.HandleFunc("/healthz", panel.health)
	mux.HandleFunc("/api/v1/server/UniProxy/config", panel.nodeConfig)
	mux.HandleFunc("/api/v1/server/UniProxy/user", panel.users)
	mux.HandleFunc("/api/v1/server/UniProxy/push", panel.traffic)

	server := &http.Server{
		Addr:              *listen,
		Handler:           panel.logRequest(mux),
		ReadHeaderTimeout: 5 * time.Second,
		ReadTimeout:       10 * time.Second,
		WriteTimeout:      10 * time.Second,
		IdleTimeout:       30 * time.Second,
	}

	panel.logger.Printf("listening on http://%s", *listen)
	panel.logger.Printf("node_id=%d token=%q", *nodeID, *token)
	if err := server.ListenAndServe(); err != nil && err != http.ErrServerClosed {
		panel.logger.Fatal(err)
	}
}

func (p *mockPanel) logRequest(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		p.logger.Printf("%s %s query=%q", r.Method, r.URL.Path, r.URL.RawQuery)
		next.ServeHTTP(w, r)
	})
}

func (p *mockPanel) health(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		methodNotAllowed(w, http.MethodGet)
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"status": "ok"})
}

func (p *mockPanel) nodeConfig(w http.ResponseWriter, r *http.Request) {
	if !p.authorize(w, r, http.MethodGet) {
		return
	}
	if notModified(w, r, nodeETag) {
		return
	}

	writeJSON(w, http.StatusOK, map[string]any{
		"server_port": 10086,
		"network":     "tcp",
		"flow":        "xtls-rprx-vision",
		"networkSettings": map[string]any{
			"header": map[string]string{"type": "none"},
		},
		"tls": 2,
		"tls_settings": map[string]any{
			"server_port": "443",
			"dest":        "www.microsoft.com",
			"server_name": "www.microsoft.com",
			"private_key": "QPEVSBdeHBCauAtGRLn_g5g-TwMikaqIsn7u8QTLinI",
			"short_id":    "0123456789abcdef",
		},
		"routes": []any{},
		"base_config": map[string]int{
			"pull_interval": 5,
			"push_interval": 5,
		},
	})
}

func (p *mockPanel) users(w http.ResponseWriter, r *http.Request) {
	if !p.authorize(w, r, http.MethodGet) {
		return
	}
	if notModified(w, r, userETag) {
		return
	}

	writeJSON(w, http.StatusOK, map[string]any{
		"users": []map[string]any{
			{
				"id":          1,
				"uuid":        "11111111-1111-4111-8111-111111111111",
				"speed_limit": 0,
			},
		},
	})
}

func (p *mockPanel) traffic(w http.ResponseWriter, r *http.Request) {
	if !p.authorize(w, r, http.MethodPost) {
		return
	}

	body, err := io.ReadAll(io.LimitReader(r.Body, 1<<20))
	if err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "cannot read body"})
		return
	}
	if !json.Valid(body) {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "body must be valid JSON"})
		return
	}

	p.logger.Printf("traffic body=%s", body)
	writeJSON(w, http.StatusOK, map[string]bool{"ok": true})
}

func (p *mockPanel) authorize(w http.ResponseWriter, r *http.Request, method string) bool {
	if r.Method != method {
		methodNotAllowed(w, method)
		return false
	}
	if r.URL.Query().Get("token") != p.token || r.URL.Query().Get("node_id") != strconv.Itoa(p.nodeID) {
		writeJSON(w, http.StatusUnauthorized, map[string]string{"error": "invalid node_id or token"})
		return false
	}
	return true
}

func notModified(w http.ResponseWriter, r *http.Request, etag string) bool {
	w.Header().Set("ETag", etag)
	w.Header().Set("Cache-Control", "no-cache")
	if r.Header.Get("If-None-Match") == etag {
		w.WriteHeader(http.StatusNotModified)
		return true
	}
	return false
}

func methodNotAllowed(w http.ResponseWriter, allowed string) {
	w.Header().Set("Allow", allowed)
	writeJSON(w, http.StatusMethodNotAllowed, map[string]string{
		"error": fmt.Sprintf("use %s", allowed),
	})
}

func writeJSON(w http.ResponseWriter, status int, value any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(value)
}
