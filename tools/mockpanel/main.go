// Command mockpanel implements the SSPanel master WebAPI for local development.
package main

import (
	"encoding/base64"
	"encoding/json/jsontext"
	"encoding/json/v2"
	"flag"
	"fmt"
	"log"
	"net/http"
	"strconv"
	"time"
)

const uuid = "11111111-1111-4111-8111-111111111111"

func main() {
	listen := flag.String("listen", "127.0.0.1:9897", "HTTP listen address")
	token := flag.String("token", "dev-token", "expected WebAPI key")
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
	mux := http.NewServeMux()
	mux.HandleFunc("/healthz", func(w http.ResponseWriter, r *http.Request) { writeJSON(w, map[string]string{"status": "ok"}) })
	mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		log.Printf("%s %s", r.Method, r.URL.Path)
		if r.URL.Query().Get("key") != *token {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		nodePath := fmt.Sprintf("/mod_mu/nodes/%d/info", *nodeID)
		if r.URL.Path != nodePath && r.URL.Path != "/mod_mu/func/detect_rules" && r.URL.Query().Get("node_id") != strconv.Itoa(*nodeID) {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		var data any = []any{}
		switch r.URL.Path {
		case nodePath:
			if r.Method != http.MethodGet {
				w.WriteHeader(http.StatusMethodNotAllowed)
				return
			}
			data = map[string]any{"sort": sort, "type": "development-panel", "version": "2026.11", "server": "127.0.0.1", "node_speedlimit": 0, "custom_config": custom}
		case "/mod_mu/users":
			if r.Method != http.MethodGet {
				w.WriteHeader(http.StatusMethodNotAllowed)
				return
			}
			data = []any{user}
		case "/mod_mu/func/detect_rules":
			if r.Method != http.MethodGet {
				w.WriteHeader(http.StatusMethodNotAllowed)
				return
			}
		case "/mod_mu/users/traffic", "/mod_mu/users/aliveip", "/mod_mu/users/detectlog":
			if r.Method != http.MethodPost {
				w.WriteHeader(http.StatusMethodNotAllowed)
				return
			}
			var body struct {
				Data []jsontext.Value `json:"data"`
			}
			if err := json.UnmarshalRead(http.MaxBytesReader(w, r.Body, 1<<20), &body); err != nil {
				w.WriteHeader(http.StatusBadRequest)
				return
			}
			log.Printf("received %d report rows", len(body.Data))
		default:
			w.WriteHeader(http.StatusNotFound)
			return
		}
		writeJSON(w, map[string]any{"ret": 1, "data": data})
	})
	server := &http.Server{Addr: *listen, Handler: mux, ReadHeaderTimeout: 5 * time.Second, ReadTimeout: 10 * time.Second, WriteTimeout: 10 * time.Second, IdleTimeout: 30 * time.Second}
	log.Printf("SSPanel mock listening at http://%s; protocol=%s port=%d; credentials are public test values", *listen, *protocol, *port)
	log.Fatal(server.ListenAndServe())
}

func writeJSON(w http.ResponseWriter, data any) {
	w.Header().Set("Content-Type", "application/json")
	if err := json.MarshalWrite(w, data); err != nil {
		log.Print("write response failed")
	}
}
