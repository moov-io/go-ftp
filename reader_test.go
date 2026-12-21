// Copyright 2026 The Moov Authors
// Use of this source code is governed by an Apache License
// license that can be found in the LICENSE file.

package go_ftp_test

import (
	"fmt"
	"io"
	"net"
	"os"
	"path/filepath"
	"testing"
	"time"

	go_ftp "github.com/moov-io/go-ftp"

	"github.com/stretchr/testify/require"
	"goftp.io/server/v2"
	"goftp.io/server/v2/driver/file"
)

func newReaderTestClient(t *testing.T, root string) go_ftp.Client {
	t.Helper()

	driver, err := file.NewDriver(root)
	require.NoError(t, err)

	ln, err := net.Listen("tcp", "127.0.0.1:0")
	require.NoError(t, err)
	port := ln.Addr().(*net.TCPAddr).Port
	require.NoError(t, ln.Close())

	svc, err := server.NewServer(&server.Options{
		Driver:   driver,
		Port:     port,
		Hostname: "127.0.0.1",
		Auth:     &server.SimpleAuth{Name: "admin", Password: "123456"},
		Perm:     server.NewSimplePerm("user", "group"),
		Logger:   &server.DiscardLogger{},
	})
	require.NoError(t, err)

	errCh := make(chan error, 1)
	go func() {
		errCh <- svc.ListenAndServe()
	}()
	t.Cleanup(func() {
		_ = svc.Shutdown()
		select {
		case <-errCh:
		case <-time.After(2 * time.Second):
		}
	})

	addr := fmt.Sprintf("127.0.0.1:%d", port)
	deadline := time.Now().Add(5 * time.Second)
	for {
		c, err := net.DialTimeout("tcp", addr, 100*time.Millisecond)
		if err == nil {
			c.Close()
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("test FTP server did not start: %v", err)
		}
		time.Sleep(20 * time.Millisecond)
	}

	client, err := go_ftp.NewClient(go_ftp.ClientConfig{
		Hostname: addr,
		Username: "admin",
		Password: "123456",
		Timeout:  5 * time.Second,
	})
	require.NoError(t, err)
	t.Cleanup(func() { _ = client.Close() })
	return client
}

func TestReaderMissingFileKeepsWorkingDirectory(t *testing.T) {
	root := t.TempDir()
	require.NoError(t, os.Mkdir(filepath.Join(root, "sub"), 0o755))
	require.NoError(t, os.WriteFile(filepath.Join(root, "sub", "a.txt"), []byte("in sub"), 0o644))
	require.NoError(t, os.WriteFile(filepath.Join(root, "root.txt"), []byte("in root"), 0o644))

	client := newReaderTestClient(t, root)

	for _, path := range []string{"sub/missing.txt", "missing.txt"} {
		t.Run(path, func(t *testing.T) {
			f, err := client.Reader(path)
			require.ErrorContains(t, err, fmt.Sprintf("retrieving %s failed", path))
			require.Nil(t, f)

			open, err := client.Open("root.txt")
			require.NoError(t, err)
			t.Cleanup(func() { _ = open.Close() })
			bs, err := io.ReadAll(open)
			require.NoError(t, err)
			require.Equal(t, "in root", string(bs))

			reader, err := client.Reader("sub/a.txt")
			require.NoError(t, err)
			bs, err = io.ReadAll(reader)
			require.NoError(t, err)
			require.Equal(t, "in sub", string(bs))
			require.NoError(t, reader.Close())
		})
	}
}
