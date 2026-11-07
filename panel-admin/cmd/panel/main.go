package main

import (
	"context"
	"errors"
	"fmt"
	"log"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/Albert-Zhan/xrayR/panel-admin/internal/certificates"
	"github.com/Albert-Zhan/xrayR/panel-admin/internal/config"
	"github.com/Albert-Zhan/xrayR/panel-admin/internal/httpapi"
	"github.com/Albert-Zhan/xrayR/panel-admin/internal/secret"
	"github.com/Albert-Zhan/xrayR/panel-admin/internal/store"
	"github.com/redis/go-redis/v9"
)

func main() {
	if err := run(); err != nil {
		log.Print(err)
		os.Exit(1)
	}
}
func run() error {
	if len(os.Args) > 1 && os.Args[1] == "init-env" {
		return initEnv()
	}
	if len(os.Args) > 1 && os.Args[1] != "serve" {
		return errors.New("usage: panel [serve|init-env]")
	}
	if err := config.LoadEnv(".env"); err != nil {
		return err
	}
	cfg, err := config.Load()
	if err != nil {
		return err
	}
	s, err := store.Open(cfg.MySQLDSN, cfg.MasterKey)
	if err != nil {
		return err
	}
	defer s.Close()
	if err := s.Bootstrap(cfg.AdminName, cfg.AdminPassword); err != nil {
		return err
	}
	options, err := redis.ParseURL(cfg.RedisURL)
	if err != nil {
		return errors.New("invalid PANEL_REDIS_URL")
	}
	options.ContextTimeoutEnabled = true
	options.DialTimeout = 3 * time.Second
	options.ReadTimeout = 2 * time.Second
	options.WriteTimeout = 2 * time.Second
	r := redis.NewClient(options)
	defer r.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	err = r.Ping(ctx).Err()
	cancel()
	if err != nil {
		return errors.New("Redis connection failed")
	}
	app, err := httpapi.New(cfg, s, r)
	if err != nil {
		return err
	}
	server := &http.Server{Addr: cfg.Listen, Handler: app.Router, ReadHeaderTimeout: 5 * time.Second, ReadTimeout: 20 * time.Second, WriteTimeout: 20 * time.Second, IdleTimeout: 60 * time.Second, MaxHeaderBytes: 16 << 10}
	shutdown, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	workerDone := make(chan struct{})
	go func() { defer close(workerDone); (&certificates.Manager{Store: s}).Run(shutdown) }()
	defer func() { stop(); <-workerDone }()
	result := make(chan error, 1)
	go func() { log.Printf("Panel Admin listening on %s", cfg.Listen); result <- server.ListenAndServe() }()
	select {
	case err := <-result:
		if !errors.Is(err, http.ErrServerClosed) {
			return err
		}
		return nil
	case <-shutdown.Done():
		ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
		defer cancel()
		return server.Shutdown(ctx)
	}
}

func initEnv() error {
	f, err := os.OpenFile(".env", os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
	if err != nil {
		return errors.New("could not create .env; existing files are never overwritten")
	}
	dbPassword, redisPassword := secret.Token(), secret.Token()
	data := fmt.Sprintf(`# Generated credentials. Back up this file with the database; do not commit it.
PANEL_LISTEN="0.0.0.0:8080"
PANEL_PUBLIC_URL="http://127.0.0.1:8080"
PANEL_MYSQL_DSN="panel_admin:%s@tcp(mysql:3306)/panel_admin?charset=utf8mb4&parseTime=true&loc=UTC"
PANEL_REDIS_URL="redis://:%s@redis:6379/0"
PANEL_REDIS_PREFIX="panel-admin"
PANEL_MASTER_KEY="%s"
PANEL_ADMIN_NAME="admin"
PANEL_ADMIN_PASSWORD="%s"
PANEL_WEB_DIR="web/dist"
PANEL_TRUSTED_PROXIES=""
PANEL_DB_PASSWORD="%s"
MYSQL_ROOT_PASSWORD="%s"
PANEL_REDIS_PASSWORD="%s"
`, dbPassword, redisPassword, secret.Token(), secret.Token()[:24], dbPassword, secret.Token(), redisPassword)
	_, writeErr := f.WriteString(data)
	closeErr := f.Close()
	if err := errors.Join(writeErr, closeErr); err != nil {
		os.Remove(".env")
		return err
	}
	fmt.Println("Created .env with independent random credentials. Edit PANEL_PUBLIC_URL and read the initial administrator password from this file.")
	return nil
}
