package config

import "testing"

func validConfig() Config {
	return Config{Gateway: Gateway{Endpoint: "http://127.0.0.1:8080/mcp"}}
}

func TestValidateRejectsRemoteHTTPGatewayByDefault(t *testing.T) {
	cfg := validConfig()
	cfg.Gateway.Endpoint = "http://gateway.example/mcp"
	if err := cfg.Validate(); err == nil {
		t.Fatal("Validate accepted a non-loopback HTTP gateway endpoint without explicit opt-in")
	}
}

func TestValidateAllowsRemoteHTTPGatewayOnlyWithExplicitOptIn(t *testing.T) {
	cfg := validConfig()
	cfg.Gateway.Endpoint = "http://gateway.example/mcp"
	cfg.Gateway.AllowInsecureHTTP = true
	if err := cfg.Validate(); err != nil {
		t.Fatalf("Validate rejected explicit isolated-test opt-in: %v", err)
	}
}

func TestValidateRejectsRemoteHTTPAuthorizationAuthorityByDefault(t *testing.T) {
	cfg := validConfig()
	cfg.Auth = Auth{
		Enabled: true, AuthorityURL: "http://auth.example", Issuer: "http://auth.example/as",
		Audience: "https://mcp.example/mcp", ClientID: "client", ClientSecretEnv: "CLIENT_SECRET",
	}
	if err := cfg.Validate(); err == nil {
		t.Fatal("Validate accepted a non-loopback HTTP authorization authority without explicit opt-in")
	}
}

func TestValidateAllowsLoopbackHTTPAuthorizationAuthority(t *testing.T) {
	cfg := validConfig()
	cfg.Auth = Auth{
		Enabled: true, AuthorityURL: "http://127.0.0.1:8092", Issuer: "http://127.0.0.1:8092/as",
		Audience: "http://127.0.0.1:8080/mcp", ClientID: "client", ClientSecretEnv: "CLIENT_SECRET",
	}
	if err := cfg.Validate(); err != nil {
		t.Fatalf("Validate rejected loopback HTTP authority: %v", err)
	}
}

func TestValidateRequiresExplicitOptInForRemoteHTTPAuthorizationAuthority(t *testing.T) {
	cfg := validConfig()
	cfg.Auth = Auth{
		Enabled: true, AuthorityURL: "http://auth.example", Issuer: "http://auth.example/as",
		Audience: "https://mcp.example/mcp", ClientID: "client", ClientSecretEnv: "CLIENT_SECRET", AllowInsecureHTTP: true,
	}
	if err := cfg.Validate(); err != nil {
		t.Fatalf("Validate rejected explicit isolated-test opt-in: %v", err)
	}
}
