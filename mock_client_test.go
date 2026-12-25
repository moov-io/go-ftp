// Copyright 2022 The Moov Authors
// Use of this source code is governed by an Apache License
// license that can be found in the LICENSE file.

package go_ftp_test

import (
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"

	ftp "github.com/moov-io/go-ftp"

	"github.com/stretchr/testify/require"
)

func TestMockClient(t *testing.T) {
	client := ftp.NewMockClient(t)
	require.NoError(t, client.Ping())
	defer require.NoError(t, client.Close())

	_, err := client.Open("/missing.txt")
	require.Error(t, err)

	err = client.Delete("/missing.txt")
	require.NoError(t, err)

	body := io.NopCloser(strings.NewReader("contents"))
	err = client.UploadFile("/exists.txt", body)
	require.NoError(t, err)

	client.UploadFileErr = errors.New("bad error")
	err = client.UploadFile("/exists.txt", body)
	require.Error(t, err)

	paths, err := client.ListFiles("/")
	require.NoError(t, err)
	require.Len(t, paths, 1)
	require.Equal(t, "/exists.txt", paths[0])
}

func TestMockClient_ListAndOpenFiles(t *testing.T) {
	client := ftp.NewMockClient(t)
	require.NoError(t, client.Ping())
	defer require.NoError(t, client.Close())

	require.NoError(t, os.MkdirAll(filepath.Join(client.Dir(), "path"), 0o755))
	require.NoError(t, client.UploadFile("/path/f1.txt", io.NopCloser(strings.NewReader("foo"))))
	require.NoError(t, client.UploadFile("/path/f2.txt", io.NopCloser(strings.NewReader("foo"))))

	foundFiles, err := client.ListFiles("/path/")
	require.NoError(t, err)
	require.Len(t, foundFiles, 2)

	for _, file := range foundFiles {
		found, err := client.Open(file)
		require.NoError(t, err)
		require.NotNil(t, found)
		require.False(t, found.ModTime.IsZero())
		stat, err := found.Stat()
		require.NoError(t, err)
		require.NotNil(t, stat)

		contents, err := io.ReadAll(found.Contents)
		require.NoError(t, err)
		require.Equal(t, "foo", string(contents))
		require.NoError(t, found.Close())

		// Consume the file with Reader
		found, err = client.Reader(file)
		require.NoError(t, err)
		require.NotNil(t, found)

		contents, err = io.ReadAll(found.Contents)
		require.NoError(t, err)
		require.Equal(t, "foo", string(contents))
		require.NoError(t, found.Close())
	}

	// Walk the directory and list files
	var walkedFiles []string
	err = client.Walk("/path/", func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		walkedFiles = append(walkedFiles, path)
		return nil
	})
	require.NoError(t, err)
	require.ElementsMatch(t, walkedFiles, []string{"/path/f1.txt", "/path/f2.txt"})
}

func TestMockClient_UploadRequiresDirectory(t *testing.T) {
	client := ftp.NewMockClient(t)

	err := client.UploadFile("/dir/does/not/exist.txt", io.NopCloser(strings.NewReader("no data")))
	require.Error(t, err)
}

func TestMockClient_WalkMissingDir(t *testing.T) {
	client := ftp.NewMockClient(t)

	err := client.Walk("does/not/exist", func(path string, d fs.DirEntry, err error) error {
		return nil
	})
	require.Error(t, err)
}

func TestMockClient_MatchesRealClient(t *testing.T) {
	client := ftp.NewMockClient(t)

	require.NoError(t, os.MkdirAll(filepath.Join(client.Dir(), "archive", "sub"), 0o755))
	require.NoError(t, os.WriteFile(filepath.Join(client.Dir(), "archive", "old.txt"), []byte("old"), 0o644))
	require.NoError(t, os.WriteFile(filepath.Join(client.Dir(), "archive", "sub", "x.txt"), []byte("x"), 0o644))
	require.NoError(t, os.WriteFile(filepath.Join(client.Dir(), "first.txt"), []byte("first"), 0o644))

	// ListFiles returns files only, not subdirectories.
	files, err := client.ListFiles("archive")
	require.NoError(t, err)
	require.Equal(t, []string{"archive/old.txt"}, files)

	files, err = client.ListFiles("/")
	require.NoError(t, err)
	require.Equal(t, []string{"/first.txt"}, files)

	// ListFiles on a missing directory returns an empty list and does not
	// create the directory.
	files, err = client.ListFiles("does/not/exist")
	require.NoError(t, err)
	require.Empty(t, files)
	_, err = os.Stat(filepath.Join(client.Dir(), "does"))
	require.ErrorIs(t, err, os.ErrNotExist)

	// Walk returns paths with dir as the prefix, as the real client does.
	walk := func(dir string) []string {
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
	require.ElementsMatch(t, []string{"archive/old.txt", "archive/sub", "archive/sub/x.txt"}, walk("archive"))
	require.ElementsMatch(t, []string{"/archive/old.txt", "/archive/sub", "/archive/sub/x.txt"}, walk("/archive/"))
	require.ElementsMatch(t, []string{"archive", "archive/old.txt", "archive/sub", "archive/sub/x.txt", "first.txt"}, walk("."))
	require.ElementsMatch(t, []string{"/archive", "/archive/old.txt", "/archive/sub", "/archive/sub/x.txt", "/first.txt"}, walk(""))

	// Walk on a missing directory returns an error.
	err = client.Walk("does/not/exist", func(p string, d fs.DirEntry, err error) error {
		return nil
	})
	require.Error(t, err)

	// UploadFile with nil contents returns an error.
	err = client.UploadFile("nil.txt", nil)
	require.ErrorContains(t, err, "nil contents")
}

func TestMockClient_ListFilesCaseInsensitive(t *testing.T) {
	client := ftp.NewMockClient(t)
	root := client.Dir()
	for _, name := range []string{"Upper/Sub/names.txt", "Upper/Sub/Deep/d.txt", "Upper/top.txt", "first.txt"} {
		full := filepath.Join(root, name)
		require.NoError(t, os.MkdirAll(filepath.Dir(full), 0o755))
		require.NoError(t, os.WriteFile(full, []byte("x"), 0o644))
	}

	// The real client matches the directory without regard to case, and
	// returns the names with the case on the server.
	tests := []struct {
		dir  string
		want []string
	}{
		{"upper", []string{"Upper/top.txt"}},
		{"UPPER/sub", []string{"Upper/Sub/names.txt"}},
		{"upper/SUB/", []string{"Upper/Sub/names.txt"}},
		{"/upper/sub", []string{"/Upper/Sub/names.txt"}},
		{"UPPER/SUB/deep", []string{"Upper/Sub/Deep/d.txt"}},
		{"Upper", []string{"Upper/top.txt"}},
		{"upper/missing", nil},
		{"UPPER/top.txt", nil},
		{"Upper/Sub/../Sub", []string{"Upper/Sub/names.txt"}},
	}
	for _, tt := range tests {
		t.Run(fmt.Sprintf("dir=%q", tt.dir), func(t *testing.T) {
			files, err := client.ListFiles(tt.dir)
			require.NoError(t, err)
			require.ElementsMatch(t, tt.want, files)
		})
	}
}
