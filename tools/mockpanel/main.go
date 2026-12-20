// Command mockpanel implements the RelayPanel node API for local development.
package main

import (
	"encoding/base64"
	"encoding/json/jsontext"
	"encoding/json/v2"
	"flag"
	"fmt"
	"log"
	"net"
	"net/http"
	"strconv"
	"time"

	"github.com/Albert-Zhan/relay-node/api"
)

const uuid = "11111111-1111-4111-8111-111111111111"

func main() {
	listen := flag.String("listen", "127.0.0.1:9897", "HTTP listen address")
	token := flag.String("token", "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa", "expected machine token")
	nodeID := flag.Int("node-id", 1, "node ID")
	port := flag.Int("port", 10086, "proxy listening port")
	protocol := flag.String("protocol", "vmess", "vmess, ss2022 or trojan")
	network := flag.String("network", "tcp", "tcp, ws, grpc or httpupgrade")
	flag.Parse()
	sort := 11
	switch *protocol {
	case "vmess":
	case "ss2022":
		sort = 1
	case "trojan":
		sort = 14
	default:
		log.Fatal("protocol must be vmess, ss2022 or trojan")
	}
	if *nodeID <= 0 || *port < 1 || *port > 65535 || *token == "" {
		log.Fatal("invalid node ID, port or key")
	}
	if *protocol == "ss2022" && *network != "tcp" {
		log.Fatal("SS2022 uses native TCP/UDP")
	}
	custom := map[string]any{"offset_port_node": *port, "network": *network, "path": "/dev", "servicename": "dev"}
	user := map[string]any{"id": 1, "uuid": uuid, "node_speedlimit": 0}
	if sort == 1 {
		custom["method"] = "2022-blake3-aes-128-gcm"
		custom["server_key"] = base64.StdEncoding.EncodeToString(make([]byte, 16))
		user = map[string]any{"id": 1, "passwd": base64.StdEncoding.EncodeToString([]byte(uuid[:16])), "node_speedlimit": 0}
	}
	info := map[string]any{"sort": sort, "node_speedlimit": 0, "custom_config": custom}
	var cert *api.CertificateBundle
	if *protocol == "trojan" {
		host, _, err := net.SplitHostPort(*listen)
		if err != nil || !net.ParseIP(host).IsLoopback() {
			log.Fatal("the TLS mock requires a loopback listen IP")
		}
		cert, err = localBundle()
		if err != nil {
			log.Fatal(err)
		}
		custom["host"] = "localhost"
		info["extensions"] = map[string]any{"relay_node": map[string]any{
			"version": 1, "certificate": api.CertificateReference{Source: "panel", ID: cert.ID, Revision: cert.Revision, ServerName: "localhost"},
		}}
	}
	mux := http.NewServeMux()
	mux.HandleFunc("/healthz", func(w http.ResponseWriter, r *http.Request) { writeJSON(w, map[string]string{"status": "ok"}) })
	mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		log.Printf("%s %s", r.Method, r.URL.Path)
		if r.Header.Get("Authorization") != "Bearer "+*token || r.Header.Get("X-Relay-Machine") != "1" || r.URL.Query().Has("key") {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		if r.URL.Path == "/api/node/v1/machine" {
			writeJSON(w, map[string]any{"ok": true, "data": map[string]any{"machine_id": 1, "node_ids": []int{*nodeID}, "limits": map[string]any{}}})
			return
		}
		if r.Header.Get("X-Relay-Node") != strconv.Itoa(*nodeID) {
			http.NotFound(w, r)
			return
		}
		nodePath := fmt.Sprintf("/api/node/v1/nodes/%d/info", *nodeID)
		switch r.URL.Path {
		case "/api/node/v1/certificate", "/api/node/v1/certificate/status":
			if cert == nil {
				http.NotFound(w, r)
				return
			}
			w.Header().Set("Cache-Control", "no-store")
			if r.URL.Path == "/api/node/v1/certificate" && r.Method == http.MethodGet {
				writeJSON(w, cert)
			} else if r.URL.Path == "/api/node/v1/certificate/status" && r.Method == http.MethodPost {
				writeJSON(w, map[string]bool{"ok": true})
			} else {
				w.WriteHeader(http.StatusMethodNotAllowed)
			}
			return
		case "/api/node/v1/users", "/api/node/v1/rules", "/api/node/v1/online", "/api/node/v1/audit":
			if r.URL.Query().Get("node_id") != strconv.Itoa(*nodeID) {
				w.WriteHeader(http.StatusNotFound)
				return
			}
		}
		var data any = []any{}
		switch r.URL.Path {
		case nodePath:
			if r.Method != http.MethodGet {
				w.WriteHeader(http.StatusMethodNotAllowed)
				return
			}
			data = info
		case "/api/node/v1/users":
			if r.Method != http.MethodGet {
				w.WriteHeader(http.StatusMethodNotAllowed)
				return
			}
			data = []any{user}
		case "/api/node/v1/rules":
			if r.Method != http.MethodGet {
				w.WriteHeader(http.StatusMethodNotAllowed)
				return
			}
		case "/api/node/v1/traffic", "/api/node/v1/online", "/api/node/v1/audit":
			if r.Method != http.MethodPost {
				w.WriteHeader(http.StatusMethodNotAllowed)
				return
			}
			var body struct {
				BatchID string           `json:"batch_id"`
				Data    []jsontext.Value `json:"data"`
			}
			if err := json.UnmarshalRead(http.MaxBytesReader(w, r.Body, 1<<20), &body); err != nil {
				w.WriteHeader(http.StatusBadRequest)
				return
			}
			if r.URL.Path == "/api/node/v1/traffic" {
				writeJSON(w, map[string]any{"ok": true, "batch_id": body.BatchID})
				return
			}
			log.Printf("received %d report rows", len(body.Data))
		default:
			w.WriteHeader(http.StatusNotFound)
			return
		}
		writeJSON(w, map[string]any{"ok": true, "data": data})
	})
	server := &http.Server{Addr: *listen, Handler: mux, ReadHeaderTimeout: 5 * time.Second, ReadTimeout: 10 * time.Second, WriteTimeout: 10 * time.Second, IdleTimeout: 30 * time.Second}
	log.Printf("RelayPanel mock listening at http://%s; protocol=%s port=%d; credentials are public test values", *listen, *protocol, *port)
	log.Fatal(server.ListenAndServe())
}

func writeJSON(w http.ResponseWriter, data any) {
	w.Header().Set("Content-Type", "application/json")
	if err := json.MarshalWrite(w, data); err != nil {
		log.Print("write response failed")
	}
}
