package main

import (
	"context"
	"crypto/rand"
	"encoding/base64"
	"fmt"
	"os"
	"strings"

	"github.com/swiftugandan/emgp-gateway/internal/app"
	"github.com/swiftugandan/emgp-gateway/internal/config"
	"github.com/swiftugandan/emgp-gateway/internal/server"
	"github.com/swiftugandan/emgp-gateway/internal/telemetry"
	"github.com/swiftugandan/emgp-gateway/internal/version"
)

func main() {
	os.Exit(run(os.Args[1:]))
}

func run(args []string) int {
	if len(args) == 0 {
		return usage()
	}
	switch args[0] {
	case "serve":
		return cmdServe(args[1:])
	case "validate":
		return cmdValidate(args[1:])
	case "status":
		return cmdStatus(args[1:])
	case "doctor":
		return cmdDoctor(args[1:])
	case "keys":
		return cmdKeys(args[1:])
	case "version", "-v", "--version":
		fmt.Printf("emgp-gateway %s (%s)\n", version.Version, version.Commit)
		return 0
	case "-h", "--help", "help":
		return usage()
	default:
		fmt.Fprintf(os.Stderr, "unknown command %q\n", args[0])
		return usage()
	}
}

func usage() int {
	fmt.Fprintf(os.Stderr, `emgp-gateway %s — MCP gateway

Usage:
  emgp-gateway serve -c FILE         Load FILE and serve
  emgp-gateway validate -c FILE      Print every config error with path and hint
  emgp-gateway status -c FILE [--json]
                                     Table of listen, routes and digest (live
                                     admin API when reachable; else config)
  emgp-gateway doctor -c FILE        PASS/FAIL/SKIP checks; exit 1 on failure
  emgp-gateway keys gen              Print a cursor key ring (kid:base64)
  emgp-gateway version

Examples:
  emgp-gateway validate -c conformance/gateway.ci.json
  emgp-gateway status -c conformance/gateway.ci.json
  emgp-gateway doctor -c conformance/gateway.ci.json
  emgp-gateway serve -c conformance/gateway.ci.json
`, version.Version)
	return 2
}

func configPath(args []string) (string, []string, error) {
	path := ""
	var rest []string
	for i := 0; i < len(args); i++ {
		a := args[i]
		switch {
		case a == "-c" || a == "--config":
			if i+1 >= len(args) {
				return "", nil, fmt.Errorf("%s needs a path", a)
			}
			path = args[i+1]
			i++
		case strings.HasPrefix(a, "-c="):
			path = strings.TrimPrefix(a, "-c=")
		case a == "-h" || a == "--help":
			return "", []string{"-h"}, nil
		default:
			rest = append(rest, a)
		}
	}
	return path, rest, nil
}

func cmdServe(args []string) int {
	path, rest, err := configPath(args)
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		return 2
	}
	if len(rest) == 1 && rest[0] == "-h" {
		fmt.Println("Usage: emgp-gateway serve -c FILE\nExample: emgp-gateway serve -c gateway.json")
		return 0
	}
	if path == "" {
		fmt.Fprintln(os.Stderr, "serve needs -c FILE")
		return 2
	}
	cfg, err := config.Load(path)
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		return 1
	}
	logger := telemetry.NewLogger(cfg.Log)
	gw, err := app.New(cfg)
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		return 1
	}
	srv, err := server.New(cfg, gw, server.Options{
		ConfigPath: path,
		Logger:     logger,
		Build: func(c *config.Config) (server.Gateway, error) {
			return app.New(c)
		},
	})
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		return 1
	}
	logger.Info("starting", "version", version.Version, "digest", cfg.Digest(), "listen", cfg.Listen.Addr)
	if err := srv.Run(context.Background()); err != nil {
		fmt.Fprintln(os.Stderr, err)
		return 1
	}
	return 0
}

func cmdValidate(args []string) int {
	path, rest, err := configPath(args)
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		return 2
	}
	if len(rest) == 1 && rest[0] == "-h" {
		fmt.Println("Usage: emgp-gateway validate -c FILE\nExample: emgp-gateway validate -c gateway.json")
		return 0
	}
	if path == "" {
		fmt.Fprintln(os.Stderr, "validate needs -c FILE")
		return 2
	}
	if _, err := config.Load(path); err != nil {
		fmt.Fprintln(os.Stderr, err)
		return 1
	}
	fmt.Println("ok")
	return 0
}

func cmdKeys(args []string) int {
	if len(args) == 0 || args[0] == "-h" || args[0] == "--help" {
		fmt.Println("Usage: emgp-gateway keys gen\nExample: export EMGP_CURSOR_KEYS=$(emgp-gateway keys gen)")
		if len(args) == 0 {
			return 2
		}
		return 0
	}
	if args[0] != "gen" {
		fmt.Fprintf(os.Stderr, "unknown keys command %q\n", args[0])
		return 2
	}
	var key [32]byte
	if _, err := rand.Read(key[:]); err != nil {
		fmt.Fprintln(os.Stderr, err)
		return 1
	}
	fmt.Printf("k1:%s\n", base64.StdEncoding.EncodeToString(key[:]))
	return 0
}
