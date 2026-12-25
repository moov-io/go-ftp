// Copyright 2026 The Moov Authors
// Use of this source code is governed by an Apache License
// license that can be found in the LICENSE file.

package go_ftp_test

import (
	"fmt"
	"net"
	"os"
	"path/filepath"
	"testing"
	"time"

	go_ftp "github.com/moov-io/go-ftp"

	"github.com/jlaffaye/ftp"
	"github.com/stretchr/testify/require"
	"goftp.io/server/v2"
	"goftp.io/server/v2/driver/file"
)

// TestDeleteMissingFileCurrentFsftp starts goftp.io/server/v2 v2.0.3 with the
// file driver. That is the library current moov/fsftp builds with
// (`go get -u`). Current fsftp replies to every failed DELE with
// 550 "File delete failed. ", so a missing-file Delete stays an error.
// The published moov/fsftp:v0.2.2 image is not started here. The tests in
// client_test.go cover that image when it runs with docker compose.
func TestDeleteMissingFileCurrentFsftp(t *testing.T) {
	root := t.TempDir()
	require.NoError(t, os.WriteFile(filepath.Join(root, "exists.txt"), []byte("ok"), 0o644))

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
			t.Fatalf("current fsftp test server did not start: %v", err)
		}
		time.Sleep(20 * time.Millisecond)
	}

	t.Run("raw DELE reply", func(t *testing.T) {
		conn, err := ftp.Dial(addr, ftp.DialWithTimeout(5*time.Second))
		require.NoError(t, err)
		require.NoError(t, conn.Login("admin", "123456"))
		t.Cleanup(func() { _ = conn.Quit() })

		err = conn.Delete("missing.txt")
		require.EqualError(t, err, `550 "File delete failed. "`)
	})

	client, err := go_ftp.NewClient(go_ftp.ClientConfig{
		Hostname: addr,
		Username: "admin",
		Password: "123456",
		Timeout:  5 * time.Second,
	})
	require.NoError(t, err)
	require.NotNil(t, client)
	t.Cleanup(func() { _ = client.Close() })
	require.NoError(t, client.Ping())

	require.NoError(t, client.Delete("exists.txt"))

	err = client.Delete("missing.txt")
	require.ErrorContains(t, err, `550 "File delete failed. "`)

	err = client.Delete("/no-existing-dir/missing.txt")
	require.ErrorContains(t, err, `550 "File delete failed. "`)
}
