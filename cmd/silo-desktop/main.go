package main

import (
	"context"
	"flag"
	"fmt"
	"log"
	"os"
	"os/signal"
	"syscall"

	"github.com/Attumm/silo/internal/config"
	"github.com/Attumm/silo/internal/desktop"
)

func main() {
	os.Args = desktop.StripLauncherArgs(os.Args)
	showVersion := flag.Bool("version", false, "Print silo version and exit")
	flag.Parse()
	if *showVersion {
		fmt.Println(config.VersionBanner())
		return
	}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	if err := desktop.Run(ctx); err != nil {
		log.Fatal(err)
	}
}
