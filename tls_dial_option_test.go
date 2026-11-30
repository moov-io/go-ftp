// Copyright 2026 The Moov Authors
// Use of this source code is governed by an Apache License
// license that can be found in the LICENSE file.

package go_ftp

import (
	"bufio"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/pem"
	"fmt"
	"io"
	"math/big"
	"net"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

func TestTlsDialOption(t *testing.T) {
	t.Run("no TLS", func(t *testing.T) {
		opt, err := tlsDialOption(nil, "")
		require.NoError(t, err)
		require.Nil(t, opt)
	})

	t.Run("TLSConfig without CAFile", func(t *testing.T) {
		cfg := &tls.Config{MinVersion: tls.VersionTLS12, ServerName: "ftp.example.com"}
		opt, err := tlsDialOption(cfg, "")
		require.NoError(t, err)
		require.NotNil(t, opt)
		// The helper must not mutate the caller's config.
		require.Equal(t, "ftp.example.com", cfg.ServerName)
		require.Nil(t, cfg.RootCAs)
	})

	t.Run("CAFile only", func(t *testing.T) {
		_, caFile := testCertificate(t)
		opt, err := tlsDialOption(nil, caFile)
		require.NoError(t, err)
		require.NotNil(t, opt)
	})

	t.Run("TLSConfig and CAFile", func(t *testing.T) {
		_, caFile := testCertificate(t)
		cfg := &tls.Config{MinVersion: tls.VersionTLS12, ServerName: "ftp.example.com"}
		opt, err := tlsDialOption(cfg, caFile)
		require.NoError(t, err)
		require.NotNil(t, opt)
		require.Nil(t, cfg.RootCAs)
	})

	t.Run("missing CAFile", func(t *testing.T) {
		opt, err := tlsDialOption(nil, "does-not-exist.pem")
		require.Error(t, err)
		require.Nil(t, opt)
	})
}

func TestNewClientTLSConfigWithoutCAFile(t *testing.T) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	require.NoError(t, err)
	t.Cleanup(func() { ln.Close() })

	done := make(chan struct{})
	go func() {
		defer close(done)
		conn, err := ln.Accept()
		if err != nil {
			return
		}
		defer conn.Close()
		// Speak plain FTP so a TLS client fails the handshake.
		_, _ = conn.Write([]byte("220 test\r\n"))
		_, _ = io.Copy(io.Discard, conn)
	}()

	client, err := NewClient(ClientConfig{
		Hostname:  ln.Addr().String(),
		Username:  "admin",
		Password:  "123456",
		Timeout:   2 * time.Second,
		TLSConfig: &tls.Config{MinVersion: tls.VersionTLS12, InsecureSkipVerify: true},
	})
	if client != nil {
		_ = client.Close()
	}
	require.Error(t, err)
	require.ErrorContains(t, err, "tls")

	_ = ln.Close()
	select {
	case <-done:
	case <-time.After(2 * time.Second):
	}
}

func TestNewClientImplicitTLS(t *testing.T) {
	cert, caFile := testCertificate(t)
	addr := startImplicitFTPSServer(t, cert)

	rootCAs := x509.NewCertPool()
	bs, err := os.ReadFile(caFile)
	require.NoError(t, err)
	require.True(t, rootCAs.AppendCertsFromPEM(bs))

	t.Run("TLSConfig only", func(t *testing.T) {
		client, err := NewClient(ClientConfig{
			Hostname: addr,
			Username: "admin",
			Password: "123456",
			Timeout:  3 * time.Second,
			TLSConfig: &tls.Config{
				MinVersion: tls.VersionTLS12,
				RootCAs:    rootCAs,
			},
		})
		require.NoError(t, err)
		require.NotNil(t, client)
		require.NoError(t, client.Ping())
		require.NoError(t, client.Close())
	})

	t.Run("CAFile only", func(t *testing.T) {
		client, err := NewClient(ClientConfig{
			Hostname: addr,
			Username: "admin",
			Password: "123456",
			Timeout:  3 * time.Second,
			CAFile:   caFile,
		})
		require.NoError(t, err)
		require.NotNil(t, client)
		require.NoError(t, client.Ping())
		require.NoError(t, client.Close())
	})
}

func testCertificate(t *testing.T) (tls.Certificate, string) {
	t.Helper()

	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	require.NoError(t, err)

	tmpl := &x509.Certificate{
		SerialNumber: big.NewInt(1),
		Subject:      pkix.Name{CommonName: "go-ftp-test"},
		NotBefore:    time.Now().Add(-time.Hour),
		NotAfter:     time.Now().Add(24 * time.Hour),
		KeyUsage:     x509.KeyUsageDigitalSignature,
		ExtKeyUsage:  []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth},
		IPAddresses:  []net.IP{net.ParseIP("127.0.0.1")},
	}
	der, err := x509.CreateCertificate(rand.Reader, tmpl, tmpl, &key.PublicKey, key)
	require.NoError(t, err)

	certPEM := pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der})
	keyDER, err := x509.MarshalECPrivateKey(key)
	require.NoError(t, err)
	keyPEM := pem.EncodeToMemory(&pem.Block{Type: "EC PRIVATE KEY", Bytes: keyDER})

	cert, err := tls.X509KeyPair(certPEM, keyPEM)
	require.NoError(t, err)

	caFile := filepath.Join(t.TempDir(), "ca.pem")
	require.NoError(t, os.WriteFile(caFile, certPEM, 0o600))
	return cert, caFile
}

func startImplicitFTPSServer(t *testing.T, cert tls.Certificate) string {
	t.Helper()

	ln, err := tls.Listen("tcp", "127.0.0.1:0", &tls.Config{
		Certificates: []tls.Certificate{cert},
		MinVersion:   tls.VersionTLS12,
	})
	require.NoError(t, err)

	done := make(chan struct{})
	go func() {
		defer close(done)
		for {
			conn, err := ln.Accept()
			if err != nil {
				return
			}
			go handleTestFTP(conn)
		}
	}()
	t.Cleanup(func() {
		ln.Close()
		select {
		case <-done:
		case <-time.After(2 * time.Second):
		}
	})
	return ln.Addr().String()
}

func handleTestFTP(conn net.Conn) {
	defer conn.Close()
	_ = conn.SetDeadline(time.Now().Add(5 * time.Second))

	w := bufio.NewWriter(conn)
	r := bufio.NewReader(conn)
	writeFTP(w, "220 test ready")

	for {
		line, err := r.ReadString('\n')
		if err != nil {
			return
		}
		cmd := strings.ToUpper(strings.TrimSpace(line))
		switch {
		case strings.HasPrefix(cmd, "USER"):
			writeFTP(w, "331 password required")
		case strings.HasPrefix(cmd, "PASS"):
			writeFTP(w, "230 logged in")
		case strings.HasPrefix(cmd, "FEAT"):
			writeFTP(w, "500 FEAT not implemented")
		case strings.HasPrefix(cmd, "TYPE"):
			writeFTP(w, "200 command ok")
		case strings.HasPrefix(cmd, "PBSZ"):
			writeFTP(w, "200 command ok")
		case strings.HasPrefix(cmd, "PROT"):
			writeFTP(w, "200 command ok")
		case strings.HasPrefix(cmd, "NOOP"):
			writeFTP(w, "200 command ok")
		case strings.HasPrefix(cmd, "QUIT"):
			writeFTP(w, "221 goodbye")
			return
		default:
			writeFTP(w, fmt.Sprintf("502 not implemented: %s", cmd))
		}
	}
}

func writeFTP(w *bufio.Writer, msg string) {
	_, _ = w.WriteString(msg + "\r\n")
	_ = w.Flush()
}
