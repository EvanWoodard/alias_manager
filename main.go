package main

import (
	"context"
	"fmt"
	"os"
	"os/signal"
	"path/filepath"

	"github.com/EvanWoodard/alias_manager/server"
)

const zshAlias = "zsh_alias"

var (
	homeDir, _ = os.UserHomeDir()
	aliasPath  = filepath.Join(homeDir, ".zsh", "am")
)

func main() {
	args := os.Args[1:]
	if len(args) > 0 {
		// These only print, so they come before anything on this computer is set up.
		switch args[0] {
		case "help", "h", "-h", "--help":
			fmt.Print(server.Help)
			return
		case "version", "-v", "--version":
			fmt.Println("alias_manager", currentVersion())
			return
		}
	}

	server.SetupShells(homeDir)

	ctx, cancel := context.WithCancel(context.Background())

	srv := server.New(aliasPath, zshAlias)

	if len(args) > 0 {
		if err := srv.RunCmd(ctx, args...); err != nil {
			os.Exit(1)
		}
		return
	}
	srv.Run(ctx)

	c := make(chan os.Signal, 1)
	// We'll accept graceful shutdowns when quit via SIGINT (Ctrl+C)
	// SIGKILL, SIGQUIT or SIGTERM (Ctrl+/) will not be caught.
	signal.Notify(c, os.Interrupt)

	// Block until we receive our signal.
	<-c
	cancel()

	os.Exit(0)
}
