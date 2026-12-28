// Package tlsx builds TLS configurations for services that use their own certificate authority.
package tlsx

import (
	"crypto/tls"
	"crypto/x509"
	"errors"
	"fmt"
	"os"
	"sync"
	"time"
)

type keypair struct {
	certFile, keyFile string

	mu       sync.Mutex
	cert     *tls.Certificate
	modified time.Time
}

// get loads the pair again when the certificate file changed. A renewal that is half written or
// broken keeps the previous certificate.
func (k *keypair) get() (*tls.Certificate, error) {
	k.mu.Lock()
	defer k.mu.Unlock()
	st, err := os.Stat(k.certFile)
	if err == nil && k.cert != nil && st.ModTime().Equal(k.modified) {
		return k.cert, nil
	}
	if err == nil {
		var c tls.Certificate
		if c, err = tls.LoadX509KeyPair(k.certFile, k.keyFile); err == nil {
			k.cert, k.modified = &c, st.ModTime()
		}
	}
	if k.cert != nil {
		return k.cert, nil
	}
	return nil, err
}

// Server returns a TLS config that picks up a renewed certificate without a restart.
func Server(certFile, keyFile string) (*tls.Config, error) {
	k := &keypair{certFile: certFile, keyFile: keyFile}
	if _, err := k.get(); err != nil {
		return nil, fmt.Errorf("tls keypair: %w", err)
	}
	return &tls.Config{
		MinVersion:     tls.VersionTLS12,
		GetCertificate: func(*tls.ClientHelloInfo) (*tls.Certificate, error) { return k.get() },
	}, nil
}

// Client returns a TLS config that trusts the system roots and the CA in caFile.
func Client(caFile string) (*tls.Config, error) {
	pem, err := os.ReadFile(caFile)
	if err != nil {
		return nil, fmt.Errorf("tls ca: %w", err)
	}
	pool, err := x509.SystemCertPool()
	if err != nil {
		pool = x509.NewCertPool()
	}
	if !pool.AppendCertsFromPEM(pem) {
		return nil, errors.New("tls ca: no certificate in " + caFile)
	}
	return &tls.Config{MinVersion: tls.VersionTLS12, RootCAs: pool}, nil
}
