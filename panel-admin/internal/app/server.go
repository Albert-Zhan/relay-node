// Package app owns the HTTP server, certificate worker and their shared resources.
package app

import (
	"context"
	"errors"
	"fmt"
	"log"
	"net"
	"net/http"
	"sync"
	"time"

	"github.com/Albert-Zhan/xrayR/panel-admin/internal/certificates"
	"github.com/Albert-Zhan/xrayR/panel-admin/internal/config"
	"github.com/Albert-Zhan/xrayR/panel-admin/internal/httpapi"
	"github.com/Albert-Zhan/xrayR/panel-admin/internal/maintenance"
	"github.com/Albert-Zhan/xrayR/panel-admin/internal/store"
	"github.com/redis/go-redis/v9"
)

func Run(ctx context.Context, cfg config.Config) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	s, err := store.Open(cfg.MySQLDSN, cfg.MasterKey)
	if err != nil {
		return err
	}
	defer s.Close()
	if err = s.Bootstrap(cfg.AdminName, cfg.AdminPassword); err != nil {
		return err
	}
	options, err := redis.ParseURL(cfg.RedisURL)
	if err != nil {
		return errors.New("invalid Redis URL")
	}
	options.ContextTimeoutEnabled = true
	options.DialTimeout = 3 * time.Second
	options.ReadTimeout = 2 * time.Second
	options.WriteTimeout = 2 * time.Second
	r := redis.NewClient(options)
	defer r.Close()
	pingCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
	err = r.Ping(pingCtx).Err()
	cancel()
	if err != nil {
		return errors.New("Redis connection failed")
	}
	api, err := httpapi.New(cfg, s, r)
	if err != nil {
		return err
	}
	listener, err := net.Listen("tcp", cfg.Listen)
	if err != nil {
		return fmt.Errorf("HTTP listen failed: %w", err)
	}
	defer listener.Close()
	server := &http.Server{Handler: api.Router, ReadHeaderTimeout: 5 * time.Second, ReadTimeout: 20 * time.Second, WriteTimeout: 20 * time.Second, IdleTimeout: 60 * time.Second, MaxHeaderBytes: 16 << 10}
	workerCtx, stopWorker := context.WithCancel(ctx)
	workerDone := make(chan struct{})
	go func() {
		defer close(workerDone)
		var wg sync.WaitGroup
		wg.Add(6)
		go func() { defer wg.Done(); (&certificates.Manager{Store: s}).Run(workerCtx) }()
		go func() { defer wg.Done(); (&maintenance.Detection{Store: s}).Run(workerCtx) }()
		go func() { defer wg.Done(); (&maintenance.Commerce{Store: s}).Run(workerCtx) }()
		go func() { defer wg.Done(); api.Payments.Run(workerCtx) }()
		go func() { defer wg.Done(); api.Messages.Run(workerCtx) }()
		go func() { defer wg.Done(); (&maintenance.Portal{Store: s}).Run(workerCtx) }()
		wg.Wait()
	}()
	defer func() { stopWorker(); <-workerDone }()
	defer server.Close()
	result := make(chan error, 1)
	go func() { log.Printf("Panel Admin listening on %s", listener.Addr()); result <- server.Serve(listener) }()
	select {
	case err := <-result:
		if errors.Is(err, http.ErrServerClosed) {
			return nil
		}
		return err
	case <-ctx.Done():
		grace, cancel := context.WithTimeout(context.Background(), 15*time.Second)
		defer cancel()
		return server.Shutdown(grace)
	}
}
