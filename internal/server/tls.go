package server

import (
	"crypto/tls"
	"errors"
	"fmt"
	"os"
	"sync"
	"time"
)

// TLSConfig serves the key pair in certFile and keyFile, and loads it again
// when either file changes, so a certificate that cert-manager renews in a
// mounted Secret is picked up without a restart. The files are checked at most
// once every recheck.
func TLSConfig(certFile, keyFile string, recheck time.Duration) (*tls.Config, error) {
	if certFile == "" || keyFile == "" {
		return nil, errors.New("tls: need both a certificate and a key file")
	}
	r := &reloader{certFile: certFile, keyFile: keyFile, recheck: recheck}
	if err := r.load(); err != nil {
		return nil, err
	}
	return &tls.Config{
		MinVersion:     tls.VersionTLS12,
		GetCertificate: r.get,
	}, nil
}

type reloader struct {
	certFile, keyFile string
	recheck           time.Duration

	mu      sync.Mutex
	cert    *tls.Certificate
	stamp   string // modification times and sizes the pair was loaded at
	checked time.Time
}

func (r *reloader) get(*tls.ClientHelloInfo) (*tls.Certificate, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if time.Since(r.checked) >= r.recheck {
		r.checked = time.Now()
		if s, err := r.fileStamp(); err == nil && s != r.stamp {
			// A half-written pair fails to load; keep serving the old one
			// and try again at the next check.
			_ = r.loadLocked()
		}
	}
	return r.cert, nil
}

func (r *reloader) load() error {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.checked = time.Now()
	return r.loadLocked()
}

func (r *reloader) loadLocked() error {
	s, err := r.fileStamp()
	if err != nil {
		return err
	}
	c, err := tls.LoadX509KeyPair(r.certFile, r.keyFile)
	if err != nil {
		return fmt.Errorf("tls: %w", err)
	}
	r.cert, r.stamp = &c, s
	return nil
}

// fileStamp follows symlinks, so it sees the swap a Kubernetes Secret volume
// makes when the Secret changes.
func (r *reloader) fileStamp() (string, error) {
	var s string
	for _, f := range []string{r.certFile, r.keyFile} {
		fi, err := os.Stat(f)
		if err != nil {
			return "", fmt.Errorf("tls: %w", err)
		}
		s += fmt.Sprintf("%d/%d;", fi.ModTime().UnixNano(), fi.Size())
	}
	return s, nil
}
