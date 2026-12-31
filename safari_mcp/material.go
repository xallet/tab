package main

import (
	"crypto/tls"
	"crypto/x509"
	"errors"
	"net/http"
	"net/url"
	"os"
	"sync"
	"time"
)

// material presents the host's prepared credentials to the relay. The host
// renews them during a session with update.
type material struct {
	endpoint *url.URL
	mu       sync.RWMutex
	current  connection
	base     *http.Transport
}

func newMaterial(endpointURL string, prepared *connection) (*material, error) {
	parsed, err := url.Parse(endpointURL)
	if err != nil {
		return nil, errors.New("parse Safari MCP endpoint")
	}
	m := &material{endpoint: parsed}
	if prepared == nil {
		prepared = &connection{}
	}
	return m, m.update(*prepared)
}

// update replaces the material. Certificates are read before the swap, so a
// renewal that cannot be used leaves the previous material in place.
func (m *material) update(next connection) error {
	if expired(next) {
		return errors.New("target connection material has expired")
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.base != nil && next.TLSRevision == m.current.TLSRevision {
		m.current = next
		return nil
	}
	base := http.DefaultTransport.(*http.Transport).Clone()
	if next.TLS != nil {
		if m.endpoint.Scheme != "https" {
			return errors.New("TLS connection material requires an https endpoint")
		}
		config, err := tlsConfig(next.TLS)
		if err != nil {
			return err
		}
		base.TLSClientConfig = config
	}
	if m.base != nil {
		m.base.CloseIdleConnections()
	}
	m.base, m.current = base, next
	return nil
}

func expired(c connection) bool { return !c.ExpiresAt.IsZero() && !c.ExpiresAt.After(time.Now()) }

func (m *material) RoundTrip(request *http.Request) (*http.Response, error) {
	m.mu.RLock()
	current, base := m.current, m.base
	m.mu.RUnlock()
	if expired(current) {
		return nil, errors.New("target connection material has expired")
	}
	request = request.Clone(request.Context())
	for name, value := range current.Headers {
		request.Header.Set(name, value)
	}
	return base.RoundTrip(request)
}

func (m *material) CloseIdleConnections() {
	m.mu.RLock()
	defer m.mu.RUnlock()
	m.base.CloseIdleConnections()
}

// refuseRedirect keeps the credentials on the origin the host chose.
func (m *material) refuseRedirect(request *http.Request, via []*http.Request) error {
	if request.URL.Scheme != m.endpoint.Scheme || request.URL.Host != m.endpoint.Host {
		return errors.New("Safari MCP endpoint redirected to another origin")
	}
	if len(via) >= 10 {
		return errors.New("Safari MCP endpoint redirected too many times")
	}
	return nil
}

func tlsConfig(files *tlsFiles) (*tls.Config, error) {
	config := &tls.Config{MinVersion: tls.VersionTLS12, ServerName: files.ServerName}
	if files.CAFile != "" {
		contents, err := os.ReadFile(files.CAFile)
		if err != nil {
			return nil, errors.New("read target TLS CA file")
		}
		roots, err := x509.SystemCertPool()
		if err != nil || roots == nil {
			roots = x509.NewCertPool()
		}
		if !roots.AppendCertsFromPEM(contents) {
			return nil, errors.New("target TLS CA file contains no certificates")
		}
		config.RootCAs = roots
	}
	if files.ClientCertificateFile != "" {
		certificate, err := tls.LoadX509KeyPair(files.ClientCertificateFile, files.ClientKeyFile)
		if err != nil {
			return nil, errors.New("load target TLS client certificate")
		}
		config.Certificates = []tls.Certificate{certificate}
	}
	return config, nil
}
