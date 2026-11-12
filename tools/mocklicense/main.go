// Command mocklicense signs loopback-only grants for RelayNode's local tests.
package main

import (
	"crypto/ed25519"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json/v2"
	"flag"
	"fmt"
	"log"
	"net"
	"net/http"
	"net/netip"
	"os"
	"time"
)

const testCode = "rn_AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA"

var panelIP = netip.MustParseAddr("127.0.0.1")

func main() {
	generate := flag.Bool("keygen", false, "create a temporary test key and print its public key")
	keyFile := flag.String("key-file", "", "path to the test signing key")
	listen := flag.String("listen", "127.0.0.1:19896", "loopback listen address")
	flag.Parse()
	if *keyFile == "" || flag.NArg() != 0 {
		log.Fatal("provide -key-file")
	}
	if *generate {
		public, key, err := ed25519.GenerateKey(rand.Reader)
		if err != nil {
			log.Fatal(err)
		}
		f, err := os.OpenFile(*keyFile, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
		if err != nil {
			log.Fatal(err)
		}
		_, err = f.Write(key.Seed())
		closeErr := f.Close()
		if err != nil || closeErr != nil {
			log.Fatal("could not write the test signing key")
		}
		fmt.Println(base64.RawURLEncoding.EncodeToString(public))
		return
	}
	host, _, err := net.SplitHostPort(*listen)
	ip, _ := netip.ParseAddr(host)
	if err != nil || !ip.IsLoopback() {
		log.Fatal("the mock license server requires a loopback listen address")
	}
	seed, err := os.ReadFile(*keyFile)
	if err != nil || len(seed) != ed25519.SeedSize {
		log.Fatal("invalid test signing key")
	}
	key := ed25519.NewKeyFromSeed(seed)
	mux := http.NewServeMux()
	mux.HandleFunc("GET /healthz", func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusNoContent) })
	mux.HandleFunc("POST /v1/authorize", func(w http.ResponseWriter, r *http.Request) { authorize(w, r, key) })
	server := &http.Server{Addr: *listen, Handler: mux, ReadHeaderTimeout: 3 * time.Second,
		ReadTimeout: 5 * time.Second, WriteTimeout: 5 * time.Second}
	log.Fatal(server.ListenAndServe())
}

func authorize(w http.ResponseWriter, r *http.Request, key ed25519.PrivateKey) {
	var challenge struct {
		Nonce    string       `json:"nonce"`
		PanelIPs []netip.Addr `json:"panel_ips"`
	}
	if r.Header.Get("Authorization") != "Bearer "+testCode ||
		json.UnmarshalRead(http.MaxBytesReader(w, r.Body, 1024), &challenge) != nil ||
		len(challenge.PanelIPs) != 1 || challenge.PanelIPs[0] != panelIP {
		http.Error(w, "invalid test license request", http.StatusBadRequest)
		return
	}
	nonce, err := base64.RawURLEncoding.Strict().DecodeString(challenge.Nonce)
	if err != nil || len(nonce) != 16 {
		http.Error(w, "invalid test nonce", http.StatusBadRequest)
		return
	}
	hash := sha256.Sum256([]byte(testCode))
	now := time.Now().UTC()
	payload, err := json.Marshal(map[string]any{
		"nonce": challenge.Nonce, "code_hash": hex.EncodeToString(hash[:]), "status": "active",
		"issued_at": now, "valid_until": now.Add(2 * time.Minute), "panel_ips": challenge.PanelIPs,
	})
	if err != nil {
		w.WriteHeader(http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	_ = json.MarshalWrite(w, map[string]string{
		"payload":   base64.RawURLEncoding.EncodeToString(payload),
		"signature": base64.RawURLEncoding.EncodeToString(ed25519.Sign(key, payload)),
	})
}
