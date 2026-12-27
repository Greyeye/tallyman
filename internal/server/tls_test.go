package server

import (
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/pem"
	"io"
	"math/big"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"testing"
	"time"
)

// writePair writes a self-signed certificate for localhost with the given
// serial and returns it.
func writePair(t *testing.T, dir string, serial int64) *x509.Certificate {
	t.Helper()
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	tmpl := &x509.Certificate{
		SerialNumber: big.NewInt(serial),
		Subject:      pkix.Name{CommonName: "tallyman"},
		DNSNames:     []string{"localhost"},
		IPAddresses:  []net.IP{net.ParseIP("127.0.0.1")},
		NotBefore:    time.Now().Add(-time.Hour),
		NotAfter:     time.Now().Add(time.Hour),
		KeyUsage:     x509.KeyUsageDigitalSignature,
		ExtKeyUsage:  []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth},
	}
	der, err := x509.CreateCertificate(rand.Reader, tmpl, tmpl, &key.PublicKey, key)
	if err != nil {
		t.Fatal(err)
	}
	kder, err := x509.MarshalECPrivateKey(key)
	if err != nil {
		t.Fatal(err)
	}
	write(t, filepath.Join(dir, "tls.crt"), pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der}))
	write(t, filepath.Join(dir, "tls.key"), pem.EncodeToMemory(&pem.Block{Type: "EC PRIVATE KEY", Bytes: kder}))
	c, _ := x509.ParseCertificate(der)
	return c
}

func write(t *testing.T, path string, b []byte) {
	t.Helper()
	if err := os.WriteFile(path, b, 0o600); err != nil {
		t.Fatal(err)
	}
	// Some filesystems keep coarse modification times; make each write visible.
	later := time.Now().Add(time.Duration(len(b)) * time.Millisecond)
	if err := os.Chtimes(path, later, later); err != nil {
		t.Fatal(err)
	}
}

func serial(t *testing.T, cfg *tls.Config) int64 {
	t.Helper()
	c, err := cfg.GetCertificate(&tls.ClientHelloInfo{})
	if err != nil {
		t.Fatal(err)
	}
	x, err := x509.ParseCertificate(c.Certificate[0])
	if err != nil {
		t.Fatal(err)
	}
	return x.SerialNumber.Int64()
}

func TestTLSConfigReloads(t *testing.T) {
	dir := t.TempDir()
	crt, key := filepath.Join(dir, "tls.crt"), filepath.Join(dir, "tls.key")
	writePair(t, dir, 1)

	cfg, err := TLSConfig(crt, key, 0)
	if err != nil {
		t.Fatal(err)
	}
	if got := serial(t, cfg); got != 1 {
		t.Fatalf("serial %d, want 1", got)
	}

	// Renewed: the new pair is served.
	writePair(t, dir, 2)
	if got := serial(t, cfg); got != 2 {
		t.Fatalf("after renewal: serial %d, want 2", got)
	}

	// Half written: the old pair is kept.
	write(t, key, []byte("not a key"))
	if got := serial(t, cfg); got != 2 {
		t.Fatalf("with a broken key: serial %d, want 2", got)
	}
	writePair(t, dir, 3)
	if got := serial(t, cfg); got != 3 {
		t.Fatalf("after repair: serial %d, want 3", got)
	}
}

func TestTLSConfigRecheckInterval(t *testing.T) {
	dir := t.TempDir()
	writePair(t, dir, 1)
	cfg, err := TLSConfig(filepath.Join(dir, "tls.crt"), filepath.Join(dir, "tls.key"), time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	writePair(t, dir, 2)
	if got := serial(t, cfg); got != 1 {
		t.Fatalf("checked before the interval: serial %d, want 1", got)
	}
}

func TestTLSConfigErrors(t *testing.T) {
	dir := t.TempDir()
	if _, err := TLSConfig("", "", 0); err == nil {
		t.Error("no files: want an error")
	}
	if _, err := TLSConfig(filepath.Join(dir, "none.crt"), filepath.Join(dir, "none.key"), 0); err == nil {
		t.Error("missing files: want an error")
	}
	write(t, filepath.Join(dir, "bad.crt"), []byte("x"))
	write(t, filepath.Join(dir, "bad.key"), []byte("x"))
	if _, err := TLSConfig(filepath.Join(dir, "bad.crt"), filepath.Join(dir, "bad.key"), 0); err == nil {
		t.Error("bad files: want an error")
	}
}

func TestServeTLS(t *testing.T) {
	dir := t.TempDir()
	cert := writePair(t, dir, 7)
	cfg, err := TLSConfig(filepath.Join(dir, "tls.crt"), filepath.Join(dir, "tls.key"), time.Minute)
	if err != nil {
		t.Fatal(err)
	}
	lis, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	srv := &http.Server{Handler: Handler(nil, Options{Token: "tok", Timeout: time.Second}), TLSConfig: cfg}
	go func() { _ = srv.ServeTLS(lis, "", "") }()
	t.Cleanup(func() { _ = srv.Close() })

	pool := x509.NewCertPool()
	pool.AddCert(cert)
	client := &http.Client{Transport: &http.Transport{TLSClientConfig: &tls.Config{RootCAs: pool}}}
	resp, err := client.Get("https://" + lis.Addr().String() + "/healthz")
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(resp.Body)
	if resp.StatusCode != 200 || string(body) != "ok" {
		t.Fatalf("got %d %q", resp.StatusCode, body)
	}
	if resp.TLS == nil || resp.TLS.Version < tls.VersionTLS12 {
		t.Fatalf("not served over TLS 1.2+: %+v", resp.TLS)
	}
}
