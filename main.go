package main

import (
	"errors"
	"flag"
	"fmt"
	"os"

	"github.com/Kourin1996/go-x402-example/internal/client"
	"github.com/Kourin1996/go-x402-example/internal/server"
)

func main() {
	if err := run(os.Args[1:]); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

func run(args []string) error {
	if len(args) == 0 {
		return usageError()
	}

	switch args[0] {
	case "server":
		fs := flag.NewFlagSet("server", flag.ExitOnError)

		cfg := server.Config{}

		fs.StringVar(&cfg.PayTo, "pay-to", "", "Pay To Address")
		fs.StringVar(&cfg.Port, "port", "8000", "Server Port")

		if err := fs.Parse(args[1:]); err != nil {
			return fmt.Errorf("failed to parse arguments: %w", err)
		}

		return server.Run(&cfg)
	case "client":
		fs := flag.NewFlagSet("client", flag.ExitOnError)

		cfg := client.Config{}

		fs.StringVar(&cfg.Url, "url", "", "Target URL")
		fs.StringVar(&cfg.PrivateKey, "private-key", "", "Private key of wallet")

		if err := fs.Parse(args[1:]); err != nil {
			return fmt.Errorf("failed to parse arguments: %w", err)
		}

		return client.Run(&cfg)
	default:
		return usageError()
	}
}

func usageError() error {
	return errors.New("usage: go run . [server|client]")
}
