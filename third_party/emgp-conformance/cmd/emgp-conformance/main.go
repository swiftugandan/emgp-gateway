package main

import (
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"log"
	"os"
	"os/signal"
	"syscall"

	"github.com/emgp-project/conformance/internal/authority"
	"github.com/emgp-project/conformance/internal/config"
	"github.com/emgp-project/conformance/internal/fixture"
	"github.com/emgp-project/conformance/internal/runner"
	"github.com/emgp-project/conformance/internal/suite"
)

const version = "0.3.0"

func main() {
	if len(os.Args) < 2 {
		usage()
		os.Exit(2)
	}

	switch os.Args[1] {
	case "version":
		fmt.Printf("emgp-conformance %s\n", version)
	case "list":
		if err := list(os.Args[2:]); err != nil {
			log.Printf("list failed: %v", err)
			os.Exit(1)
		}
	case "run":
		if err := run(os.Args[2:]); err != nil {
			log.Printf("run failed: %v", err)
			os.Exit(1)
		}
	case "fixture":
		if err := runFixture(os.Args[2:]); err != nil {
			log.Printf("fixture failed: %v", err)
			os.Exit(1)
		}
	case "authority":
		if err := runAuthority(os.Args[2:]); err != nil {
			log.Printf("authority failed: %v", err)
			os.Exit(1)
		}
	default:
		usage()
		os.Exit(2)
	}
}

func list(args []string) error {
	fs := flag.NewFlagSet("list", flag.ContinueOnError)
	jsonOutput := fs.Bool("json", false, "Emit the test catalogue as JSON")
	if err := fs.Parse(args); err != nil {
		return err
	}
	catalog := suite.Catalog()
	if *jsonOutput {
		data, err := json.MarshalIndent(catalog, "", "  ")
		if err != nil {
			return err
		}
		fmt.Println(string(data))
		return nil
	}
	for _, tc := range catalog {
		fmt.Printf("%-12s %-10s %s\n", tc.ID, tc.Automation, tc.Title)
	}
	return nil
}

func usage() {
	fmt.Fprintf(os.Stderr, `EMGP black-box conformance runner %s

Usage:
  emgp-conformance list [--json]
  emgp-conformance run --config examples/local-config.json
  emgp-conformance fixture --listen 0.0.0.0:8091
  emgp-conformance authority --listen 127.0.0.1:8092 --issuer http://127.0.0.1:8092/as --audience http://127.0.0.1:8080/mcp [--client-id ID] [--client-secret-env NAME] [--idp-client-id ID] [--idp-client-secret-env NAME] [--admin-token-env NAME] [--tls-cert FILE --tls-key FILE]
  emgp-conformance version

`, version)
}

func run(args []string) error {
	fs := flag.NewFlagSet("run", flag.ContinueOnError)
	configPath := fs.String("config", "emgp.json", "Path to runner configuration JSON")
	if err := fs.Parse(args); err != nil {
		return err
	}

	cfg, err := config.Load(*configPath)
	if err != nil {
		return err
	}

	r := runner.New(cfg, version)
	report, err := r.Run(context.Background())
	if err != nil {
		return err
	}

	for _, result := range report.Tests {
		fmt.Printf("%-6s %-12s %s", result.Status, result.ID, result.Title)
		if result.Message != "" {
			fmt.Printf(" — %s", result.Message)
		}
		fmt.Println()
	}
	fmt.Printf("\nOutcome: %s | pass=%d fail=%d error=%d skip=%d\n", report.Outcome, report.Counts.Pass, report.Counts.Fail, report.Counts.Error, report.Counts.Skip)
	fmt.Printf("JSON report: %s\n", cfg.Run.ReportPath)
	if cfg.Run.JUnitPath != "" {
		fmt.Printf("JUnit report: %s\n", cfg.Run.JUnitPath)
	}
	if report.Outcome == "failed" {
		return fmt.Errorf("one or more conformance tests failed")
	}
	return nil
}

func runFixture(args []string) error {
	fs := flag.NewFlagSet("fixture", flag.ContinueOnError)
	listen := fs.String("listen", "127.0.0.1:8091", "Listen address for mock MCP upstream and control API")
	if err := fs.Parse(args); err != nil {
		return err
	}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	log.Printf("starting deterministic EMGP fixture on %s", *listen)
	return fixture.Serve(ctx, *listen)
}

func runAuthority(args []string) error {
	fs := flag.NewFlagSet("authority", flag.ContinueOnError)
	listen := fs.String("listen", "127.0.0.1:8092", "Loopback listen address for the local test authority")
	issuer := fs.String("issuer", "http://127.0.0.1:8092/as", "MCP authorization-server issuer URL")
	audience := fs.String("audience", "http://127.0.0.1:8080/mcp", "Canonical protected MCP resource URI")
	clientID := fs.String("client-id", "emgp-test-client", "Pre-registered test OAuth client ID")
	secretEnv := fs.String("client-secret-env", "EMGP_AUTH_CLIENT_SECRET", "Environment variable containing test client secret")
	adminEnv := fs.String("admin-token-env", "EMGP_AUTH_ADMIN_TOKEN", "Optional environment variable protecting local admin token-mint endpoints")
	idpClientID := fs.String("idp-client-id", "", "Optional distinct OAuth client registered with the enterprise IdP (defaults to --client-id)")
	idpSecretEnv := fs.String("idp-client-secret-env", "", "Optional environment variable containing the enterprise IdP client secret (defaults to --client-secret-env)")
	tlsCert := fs.String("tls-cert", "", "TLS certificate file (required for non-loopback binds)")
	tlsKey := fs.String("tls-key", "", "TLS private key file (required for non-loopback binds)")
	if err := fs.Parse(args); err != nil {
		return err
	}
	secret := os.Getenv(*secretEnv)
	if secret == "" {
		return fmt.Errorf("set %s before starting the test authority", *secretEnv)
	}
	idpSecret := ""
	if *idpSecretEnv != "" {
		idpSecret = os.Getenv(*idpSecretEnv)
	}
	server, err := authority.New(authority.Config{
		Listen: *listen, Issuer: *issuer, Audience: *audience,
		ClientID: *clientID, ClientSecret: secret,
		IdPClientID: *idpClientID, IdPClientSecret: idpSecret,
		AdminToken: os.Getenv(*adminEnv), TLSCert: *tlsCert, TLSKey: *tlsKey,
	})
	if err != nil {
		return err
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	log.Printf("starting NON-PRODUCTION EMGP test authority on %s (issuer=%s)", *listen, *issuer)
	return server.Serve(ctx)
}
