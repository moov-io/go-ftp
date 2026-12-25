// Copyright 2026 The Moov Authors
// Use of this source code is governed by an Apache License
// license that can be found in the LICENSE file.

package go_ftp_test

import (
	"fmt"
	"io/fs"
	"net"
	"os"
	"path"
	"path/filepath"
	"testing"
	"time"

	go_ftp "github.com/moov-io/go-ftp"

	"github.com/stretchr/testify/require"
	"goftp.io/server/v2"
	"goftp.io/server/v2/driver/file"
)

func newWalkTestClient(t *testing.T, root string) go_ftp.Client {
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

func TestWalkSkipDir(t *testing.T) {
	root := t.TempDir()
	for _, name := range []string{"top/skip/a.txt", "top/skip/b.txt", "top/keep/c.txt", "top/z.txt", "top/aaa.txt"} {
		full := filepath.Join(root, name)
		require.NoError(t, os.MkdirAll(filepath.Dir(full), 0o755))
		require.NoError(t, os.WriteFile(full, []byte("data"), 0o644))
	}

	client := newWalkTestClient(t, root)

	tests := []struct {
		dir  string
		want []string
	}{
		{
			dir:  "/top",
			want: []string{"/top/skip", "/top/keep", "/top/keep/c.txt", "/top/z.txt", "/top/aaa.txt"},
		},
		{
			dir:  ".",
			want: []string{"top", "top/skip", "top/keep", "top/keep/c.txt", "top/z.txt", "top/aaa.txt"},
		},
	}
	for _, tt := range tests {
		t.Run(fmt.Sprintf("dir=%q", tt.dir), func(t *testing.T) {
			var found []string
			err := client.Walk(tt.dir, func(p string, d fs.DirEntry, err error) error {
				found = append(found, p)
				if path.Base(p) == "skip" {
					return fs.SkipDir
				}
				return nil
			})
			require.NoError(t, err)
			require.ElementsMatch(t, tt.want, found)
		})
	}
}

func TestWalkRelativeSubdirectory(t *testing.T) {
	root := t.TempDir()
	for _, name := range []string{"archive/old.txt", "archive/sub/x.txt", "top/z.txt"} {
		full := filepath.Join(root, name)
		require.NoError(t, os.MkdirAll(filepath.Dir(full), 0o755))
		require.NoError(t, os.WriteFile(full, []byte("data"), 0o644))
	}

	client := newWalkTestClient(t, root)

	walk := func(t *testing.T, dir string) []string {
		t.Helper()
		var found []string
		err := client.Walk(dir, func(p string, d fs.DirEntry, err error) error {
			if err != nil {
				return err
			}
			found = append(found, p)
			return nil
		})
		require.NoError(t, err)
		return found
	}

	// A relative subdirectory returns the same entries as the absolute path,
	// without the leading slash.
	require.ElementsMatch(t, []string{"/archive/old.txt", "/archive/sub", "/archive/sub/x.txt"}, walk(t, "/archive"))
	require.ElementsMatch(t, []string{"archive/old.txt", "archive/sub", "archive/sub/x.txt"}, walk(t, "archive"))
	require.ElementsMatch(t, []string{"archive/old.txt", "archive/sub", "archive/sub/x.txt"}, walk(t, "archive/"))
	require.ElementsMatch(t, []string{"archive/sub/x.txt"}, walk(t, "archive/sub"))
	require.ElementsMatch(t, []string{"/archive/old.txt", "/archive/sub", "/archive/sub/x.txt"}, walk(t, "/archive/"))

	// Walk(".") returns paths without a leading slash. Walk("") and Walk("/")
	// return paths with a leading slash.
	rootEntries := []string{"archive", "archive/old.txt", "archive/sub", "archive/sub/x.txt", "top", "top/z.txt"}
	require.ElementsMatch(t, rootEntries, walk(t, "."))
	var slashed []string
	for _, p := range rootEntries {
		slashed = append(slashed, "/"+p)
	}
	require.ElementsMatch(t, slashed, walk(t, ""))
	require.ElementsMatch(t, slashed, walk(t, "/"))

	// The connection is back in the previous directory after the walk, so a
	// later relative walk still works.
	require.ElementsMatch(t, []string{"top/z.txt"}, walk(t, "top"))
}

func TestUploadFileNilContents(t *testing.T) {
	root := t.TempDir()
	client := newWalkTestClient(t, root)

	err := client.UploadFile("nil.txt", nil)
	require.ErrorContains(t, err, "nil contents")

	// The client still works after the rejected upload.
	require.NoError(t, client.Ping())
	_, err = os.Stat(filepath.Join(root, "nil.txt"))
	require.ErrorIs(t, err, os.ErrNotExist)
}

func TestWalkSkipAll(t *testing.T) {
	root := t.TempDir()
	for _, name := range []string{"top/a.txt", "top/b.txt", "top/sub/c.txt", "other/d.txt"} {
		full := filepath.Join(root, name)
		require.NoError(t, os.MkdirAll(filepath.Dir(full), 0o755))
		require.NoError(t, os.WriteFile(full, []byte("data"), 0o644))
	}

	client := newWalkTestClient(t, root)

	for _, dir := range []string{".", "top", "/top"} {
		t.Run(fmt.Sprintf("dir=%q", dir), func(t *testing.T) {
			var found []string
			err := client.Walk(dir, func(p string, d fs.DirEntry, err error) error {
				found = append(found, p)
				return fs.SkipAll
			})
			// fs.SkipAll stops the walk, and Walk returns nil.
			require.NoError(t, err)
			require.Len(t, found, 1)
		})
	}

	// The connection is back in the previous directory after SkipAll.
	var found []string
	err := client.Walk("top", func(p string, d fs.DirEntry, err error) error {
		found = append(found, p)
		return nil
	})
	require.NoError(t, err)
	require.ElementsMatch(t, []string{"top/a.txt", "top/b.txt", "top/sub", "top/sub/c.txt"}, found)
}

func TestWalkReportsListingError(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("root can list a directory without read permission")
	}
	root := t.TempDir()
	for _, name := range []string{"top/locked/a.txt", "top/open/b.txt", "top/z.txt"} {
		full := filepath.Join(root, name)
		require.NoError(t, os.MkdirAll(filepath.Dir(full), 0o755))
		require.NoError(t, os.WriteFile(full, []byte("data"), 0o644))
	}
	locked := filepath.Join(root, "top", "locked")
	require.NoError(t, os.Chmod(locked, 0o000))
	t.Cleanup(func() { _ = os.Chmod(locked, 0o755) })

	client := newWalkTestClient(t, root)

	for _, dir := range []string{".", "top", "/top"} {
		t.Run(fmt.Sprintf("dir=%q", dir), func(t *testing.T) {
			err := client.Walk(dir, func(p string, d fs.DirEntry, err error) error {
				return nil
			})
			// The server cannot list top/locked, so Walk returns that error.
			require.ErrorContains(t, err, "permission denied")
		})
	}

	_, err := client.ListFiles(".")
	require.ErrorContains(t, err, "permission denied")
}
