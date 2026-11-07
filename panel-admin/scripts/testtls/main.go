// A local TLS 1.3/H2 camouflage and HTTPS destination for node interop tests.
package main

import (
	"crypto/tls"
	"flag"
	"fmt"
	"log"
	"net"
	"net/http"
	"strings"
)

func main() {
	cert := flag.String("cert", "", "certificate")
	key := flag.String("key", "", "private key")
	flag.Parse()
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		log.Fatal(err)
	}
	server := &http.Server{TLSConfig: &tls.Config{MinVersion: tls.VersionTLS13}, Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Write([]byte(strings.Repeat("panel-admin-https\n", 2048)))
	})}
	fmt.Println(listener.Addr().String())
	log.Fatal(server.ServeTLS(listener, *cert, *key))
}
