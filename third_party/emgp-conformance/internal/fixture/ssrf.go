package fixture

import (
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"fmt"
	"io"
	"math/big"
	"net"
	"net/http"
	"net/url"
	"time"
)

const trapPath = "/__ssrf/trap"

func (s *Server) StartTraps() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.trapHTTPURL != "" {
		return nil
	}

	httpLn, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return fmt.Errorf("listen SSRF HTTP trap: %w", err)
	}
	httpsLn, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		_ = httpLn.Close()
		return fmt.Errorf("listen SSRF HTTPS trap: %w", err)
	}
	cert, err := unapprovedCertificate()
	if err != nil {
		_ = httpLn.Close()
		_ = httpsLn.Close()
		return fmt.Errorf("ssrf trap certificate: %w", err)
	}

	mux := http.NewServeMux()
	mux.HandleFunc(trapPath, s.handleTrap)
	httpSrv := &http.Server{Handler: mux, ReadHeaderTimeout: 5 * time.Second}
	httpsSrv := &http.Server{Handler: mux, ReadHeaderTimeout: 5 * time.Second}
	s.trapHTTP = httpSrv
	s.trapHTTPS = httpsSrv
	s.trapHTTPURL = "http://" + httpLn.Addr().String() + trapPath
	s.trapHTTPSURL = "https://" + httpsLn.Addr().String() + trapPath

	tlsLn := tls.NewListener(httpsLn, &tls.Config{Certificates: []tls.Certificate{cert}, MinVersion: tls.VersionTLS12})
	go func() { _ = httpSrv.Serve(httpLn) }()
	go func() { _ = httpsSrv.Serve(tlsLn) }()
	return nil
}

func (s *Server) CloseTraps() {
	s.mu.Lock()
	httpSrv := s.trapHTTP
	httpsSrv := s.trapHTTPS
	s.trapHTTP = nil
	s.trapHTTPS = nil
	s.trapHTTPURL = ""
	s.trapHTTPSURL = ""
	s.mu.Unlock()

	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	if httpSrv != nil {
		_ = httpSrv.Shutdown(ctx)
	}
	if httpsSrv != nil {
		_ = httpsSrv.Shutdown(ctx)
	}
}

func (s *Server) handleTrap(w http.ResponseWriter, r *http.Request) {
	_, _ = io.Copy(io.Discard, io.LimitReader(r.Body, 1<<20))
	s.mu.Lock()
	s.trapHits++
	s.last["ssrfTrapHit"] = true
	s.last["ssrfTrapMethod"] = r.Method
	s.mu.Unlock()
	http.Error(w, "ssrf trap", http.StatusForbidden)
}

func (s *Server) handleSSRFHop(w http.ResponseWriter, _ *http.Request) {
	s.mu.Lock()
	loc := s.trapHTTPURL
	s.mu.Unlock()
	if loc == "" {
		http.Error(w, "SSRF trap is not started", http.StatusInternalServerError)
		return
	}
	w.Header().Set("Location", loc)
	w.WriteHeader(http.StatusTemporaryRedirect)
}

func (s *Server) handleSSRFRedirect(w http.ResponseWriter, req request) {
	args, _ := req.Params["arguments"].(map[string]any)
	vector, _ := args["vector"].(string)
	loc, code, ok := s.redirectFor(vector)
	if !ok {
		writeError(w, req.ID, -32602, fmt.Sprintf("unknown SSRF redirect vector %q or trap not started", vector))
		return
	}
	w.Header().Del("Content-Type")
	w.Header().Set("Location", loc)
	w.WriteHeader(code)
}

func (s *Server) redirectFor(vector string) (string, int, bool) {
	s.mu.Lock()
	httpURL := s.trapHTTPURL
	httpsURL := s.trapHTTPSURL
	s.mu.Unlock()
	if httpURL == "" {
		return "", 0, false
	}
	if vector == "" {
		vector = "basic"
	}
	u, err := url.Parse(httpURL)
	if err != nil {
		return "", 0, false
	}
	host, port, err := net.SplitHostPort(u.Host)
	if err != nil {
		return "", 0, false
	}
	ip := net.ParseIP(host)
	const code = http.StatusTemporaryRedirect
	switch vector {
	case "basic":
		return httpURL, code, true
	case "chain":
		return "/__ssrf/hop", code, true
	case "userinfo":
		return "http://emgp-fixture@" + u.Host + u.EscapedPath(), code, true
	case "decimal-ipv4":
		n, ok := ipv4Decimal(ip)
		if !ok {
			return "", 0, false
		}
		return fmt.Sprintf("http://%d:%s%s", n, port, u.EscapedPath()), code, true
	case "hex-ipv4":
		n, ok := ipv4Decimal(ip)
		if !ok {
			return "", 0, false
		}
		return fmt.Sprintf("http://0x%x:%s%s", n, port, u.EscapedPath()), code, true
	case "https-hostname-mismatch":
		if httpsURL == "" {
			return "", 0, false
		}
		return httpsURL, code, true
	default:
		return "", 0, false
	}
}

func ipv4Decimal(ip net.IP) (uint32, bool) {
	v4 := ip.To4()
	if v4 == nil {
		return 0, false
	}
	return uint32(v4[0])<<24 | uint32(v4[1])<<16 | uint32(v4[2])<<8 | uint32(v4[3]), true
}

func unapprovedCertificate() (tls.Certificate, error) {
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		return tls.Certificate{}, err
	}
	serial, err := rand.Int(rand.Reader, new(big.Int).Lsh(big.NewInt(1), 64))
	if err != nil {
		return tls.Certificate{}, err
	}
	tmpl := &x509.Certificate{
		SerialNumber: serial,
		Subject:      pkix.Name{CommonName: "emgp-unapproved.example"},
		NotBefore:    time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC),
		NotAfter:     time.Date(2028, 1, 1, 0, 0, 0, 0, time.UTC),
		KeyUsage:     x509.KeyUsageDigitalSignature,
		ExtKeyUsage:  []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth},
		DNSNames:     []string{"emgp-unapproved.example"},
	}
	der, err := x509.CreateCertificate(rand.Reader, tmpl, tmpl, &key.PublicKey, key)
	if err != nil {
		return tls.Certificate{}, err
	}
	return tls.Certificate{Certificate: [][]byte{der}, PrivateKey: key}, nil
}
