package main

import (
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"encoding/base64"
	"errors"
	"flag"
	"fmt"
	"log"
	"net"
	"net/http"
	"net/netip"
	"os"
	"os/signal"
	"strings"
	"syscall"
	"time"
)

func main() {
	if err := run(os.Args[1:]); err != nil && !errors.Is(err, flag.ErrHelp) {
		log.Fatal(err)
	}
}

func run(args []string) error {
	if len(args) == 0 {
		return errors.New("usage: relay-license-server <keygen|serve|issue|renew|revoke> [options]")
	}
	if args[0] == "keygen" {
		flags := flag.NewFlagSet("keygen", flag.ContinueOnError)
		keyFile := flags.String("key-file", "license-signing.key", "Private signing key output")
		if err := parse(flags, args[1:]); err != nil {
			return err
		}
		return keygen(*keyFile)
	}
	if args[0] == "serve" {
		return serve(args[1:])
	}
	if args[0] != "issue" && args[0] != "renew" && args[0] != "revoke" {
		return errors.New("expected keygen, serve, issue, renew or revoke")
	}
	flags := flag.NewFlagSet(args[0], flag.ContinueOnError)
	path := flags.String("db", "licenses.db", "License database")
	var id, expires string
	if args[0] != "issue" {
		flags.StringVar(&id, "id", "", "License ID printed by issue")
	}
	if args[0] != "revoke" {
		flags.StringVar(&expires, "expires", "", "Expiration date and time in RFC3339")
	}
	if err := parse(flags, args[1:]); err != nil {
		return err
	}
	if args[0] != "issue" && !validNonce(id) {
		return errors.New("provide the license ID printed by issue")
	}
	var expiry time.Time
	if args[0] != "revoke" {
		var err error
		expiry, err = time.Parse(time.RFC3339, expires)
		if err != nil || expiry.Unix() <= time.Now().Unix() {
			return errors.New("provide a future expiration as RFC3339, including the time zone")
		}
	}
	store, err := openLicenses(*path)
	if err != nil {
		return err
	}
	defer store.db.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	if args[0] == "issue" {
		id, code, err := store.issue(ctx, expiry)
		if err != nil {
			return err
		}
		fmt.Printf("ID=%s\nLicenseCode=%s\n", id, code)
		return nil
	}
	if err := store.update(ctx, id, expiry, args[0] == "revoke"); err != nil {
		return err
	}
	fmt.Printf("Updated license %s\n", id)
	return nil
}

func parse(flags *flag.FlagSet, args []string) error {
	if err := flags.Parse(args); err != nil {
		return err
	}
	if flags.NArg() != 0 {
		return errors.New("unexpected positional arguments")
	}
	return nil
}

func keygen(path string) error {
	public, private, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		return err
	}
	file, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
	if err != nil {
		return err
	}
	_, writeErr := fmt.Fprintln(file, base64.RawURLEncoding.EncodeToString(private.Seed()))
	if err := errors.Join(writeErr, file.Sync(), file.Close()); err != nil {
		_ = os.Remove(path)
		return err
	}
	fmt.Println(base64.RawURLEncoding.EncodeToString(public))
	return nil
}

func serve(args []string) error {
	flags := flag.NewFlagSet("serve", flag.ContinueOnError)
	path := flags.String("db", "licenses.db", "License database")
	keyFile := flags.String("key-file", "license-signing.key", "Private signing key")
	listen := flags.String("listen", "127.0.0.1:8090", "HTTP listen address")
	cert := flags.String("tls-cert", "", "TLS certificate file")
	tlsKey := flags.String("tls-key", "", "TLS private key file")
	if err := parse(flags, args); err != nil {
		return err
	}
	host, _, err := net.SplitHostPort(*listen)
	if err != nil {
		return errors.New("listen address must be host:port")
	}
	if (*cert == "") != (*tlsKey == "") {
		return errors.New("provide both TLS certificate and key")
	}
	ip, _ := netip.ParseAddr(host)
	if *cert == "" && !ip.IsLoopback() {
		return errors.New("plain HTTP is only allowed on loopback; configure TLS or use a reverse proxy")
	}
	data, err := os.ReadFile(*keyFile)
	if err != nil {
		return fmt.Errorf("read signing key: %w", err)
	}
	seed, err := base64.RawURLEncoding.Strict().DecodeString(strings.TrimSpace(string(data)))
	if err != nil || len(seed) != ed25519.SeedSize {
		return errors.New("invalid private signing key")
	}
	store, err := openLicenses(*path)
	if err != nil {
		return err
	}
	defer store.db.Close()
	server := &http.Server{
		Addr: *listen, Handler: newHandler(store, ed25519.NewKeyFromSeed(seed)),
		ReadHeaderTimeout: 3 * time.Second, ReadTimeout: 5 * time.Second,
		WriteTimeout: 5 * time.Second, IdleTimeout: 30 * time.Second, MaxHeaderBytes: 8 << 10,
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	shutdown := make(chan error, 1)
	go func() {
		<-ctx.Done()
		deadline, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		shutdown <- server.Shutdown(deadline)
	}()
	if *cert != "" {
		err = server.ListenAndServeTLS(*cert, *tlsKey)
	} else {
		err = server.ListenAndServe()
	}
	if errors.Is(err, http.ErrServerClosed) {
		return <-shutdown
	}
	return err
}
