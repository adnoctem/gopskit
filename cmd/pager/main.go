package main

import (
	"context"
	"fmt"
	"os"
	"os/signal"
	"syscall"

	"github.com/adnoctem/gopskit/internal/pager/app"
	"github.com/adnoctem/gopskit/internal/pager/cmd"
)

func main() {
	a, err := app.New()
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	err = cmd.NewRootCommand(a).ExecuteContext(ctx)
	stop()
	if err != nil {
		a.Log.Error(err)
		_ = a.Log.Sync()
		os.Exit(1)
	}
	_ = a.Log.Sync()
}
