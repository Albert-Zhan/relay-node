package main

import (
	"context"
	"log"
	"os"
	"os/signal"
	"syscall"

	"github.com/Albert-Zhan/xrayR/panel-admin/internal/app"
)

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	err := newRootCommand(app.Run).ExecuteContext(ctx)
	stop()
	if err != nil {
		log.Print(err)
		os.Exit(1)
	}
}
