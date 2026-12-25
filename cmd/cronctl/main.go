package main

import (
	"context"
	"os"
	"os/signal"
	"syscall"

	"github.com/9star-academy/cronctl/internal/cli"
)

var version = "dev"

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	app := cli.NewApp(version, os.Stdout, os.Stderr)
	os.Exit(app.Run(ctx, os.Args[1:]))
}
