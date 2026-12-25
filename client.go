// Copyright 2023 The Moov Authors
// Use of this source code is governed by an Apache License
// license that can be found in the LICENSE file.

package go_ftp

import (
	"bufio"
	"bytes"
	"crypto/tls"
	"crypto/x509"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/jlaffaye/ftp"
)

type ClientConfig struct {
	Hostname string
	Username string
	Password string

	// Timeout is the limit for the initial connection. A zero value means the
	// client waits with no limit.
	Timeout     time.Duration
	DisableEPSV bool

	// CAFile is an optional path to a PEM file of CA certificates. When set,
	// the client uses implicit TLS (FTPS) and adds those certificates to the
	// root CA pool. If TLSConfig is nil, the client creates a TLS 1.2+ config.
	CAFile string

	// TLSConfig, when set, enables implicit TLS (FTPS) even if CAFile is empty.
	// The client fails if a TLS session cannot be established. The config is
	// cloned; the caller retains the original. This uses implicit TLS
	// (DialWithTLS), not AUTH TLS (explicit FTPS).
	TLSConfig *tls.Config
}

type Client interface {
	Ping() error
	Close() error

	// Open returns the file at path and reads the entire contents into memory.
	// Open can use a large amount of memory for large files. Prefer Reader when
	// you want to stream the file.
	Open(path string) (*File, error)

	// Reader opens the file at path and returns a stream of its contents.
	// Callers must close the returned File.
	//
	// Network errors can occur while you read, because the library streams the
	// file from the FTP server. The client does not support more than one open
	// reader at a time.
	Reader(path string) (*File, error)

	// Delete removes the file at path. If the file is already missing, Delete
	// returns nil when the server reply looks like not-found. Current fsftp
	// (goftp.io/server/v2 v2.0.3) uses the same 550 text for every delete
	// failure, so those replies stay as errors.
	Delete(path string) error

	// UploadFile writes contents to path. The parent directory must already
	// exist on the server. UploadFile always closes contents.
	UploadFile(path string, contents io.ReadCloser) error

	// ListFiles returns the files in dir. It does not list files in
	// subdirectories. Use Walk for a recursive listing.
	//
	// The returned paths use the same style as dir: ListFiles("returns")
	// returns "returns/RET1.ach", and ListFiles("/returns") returns
	// "/returns/RET1.ach". Comparisons are case-insensitive, but the results
	// use the exact names from the server.
	ListFiles(dir string) ([]string, error)

	// Walk walks the directory tree at dir, including subdirectories, and
	// calls fn for each file and directory. Walk does not call fn for dir
	// itself.
	//
	// Follow the docs for fs.WalkDirFunc for traversal details. Walk accepts
	// fs.SkipDir so that it does not process a directory. If fn returns
	// fs.SkipAll, Walk stops and returns nil.
	//
	// fn must not call methods on the same client. Walk holds the client lock
	// while it calls fn, so a call back into the same client waits forever.
	Walk(dir string, fn fs.WalkDirFunc) error
}

func NewClient(cfg ClientConfig) (Client, error) {
	cc := &client{
		cfg: cfg,
	}

	// if err := rejectOutboundIPRange(cfg.SplitAllowedIPs(), cfg.FTP.Hostname); err != nil {
	// 	return nil, fmt.Errorf("ftp: %s is not whitelisted: %v", cfg.FTP.Hostname, err)
	// }

	_, err := cc.connection() // initial connection
	if err != nil {
		return cc, fmt.Errorf("ftp connect: %v", err)
	}
	return cc, nil
}

type client struct {
	conn *ftp.ServerConn
	cfg  ClientConfig
	mu   sync.Mutex // protects all read/write methods
}

// connection returns an ftp.ServerConn which is connected to the remote server.
// This function will attempt to establish a new connection if none exists already.
//
// connection must be called within a mutex lock as the underlying FTP client is not
// goroutine-safe.
func (cc *client) connection() (*ftp.ServerConn, error) {
	if cc == nil {
		return nil, errors.New("nil client or config")
	}

	if cc.conn != nil {
		// Verify the connection works and f not drop through and reconnect
		if err := cc.conn.NoOp(); err == nil {
			return cc.conn, nil
		} else {
			// Our connection is having issues, so retry connecting
			cc.conn.Quit()
		}
	}

	// Setup our FTP connection
	opts := []ftp.DialOption{
		ftp.DialWithTimeout(cc.cfg.Timeout),
		ftp.DialWithDisabledEPSV(cc.cfg.DisableEPSV),
	}
	tlsOpt, err := tlsDialOption(cc.cfg.TLSConfig, cc.cfg.CAFile)
	if err != nil {
		return nil, err
	}
	if tlsOpt != nil {
		opts = append(opts, *tlsOpt)
	}

	// Make the first connection
	conn, err := ftp.Dial(cc.cfg.Hostname, opts...)
	if err != nil {
		return nil, err
	}
	if err := conn.Login(cc.cfg.Username, cc.cfg.Password); err != nil {
		return nil, err
	}
	cc.conn = conn

	return cc.conn, nil
}

func tlsDialOption(conf *tls.Config, caFilePath string) (*ftp.DialOption, error) {
	if conf == nil && caFilePath == "" {
		return nil, nil
	}

	if conf == nil {
		conf = &tls.Config{
			MinVersion: tls.VersionTLS12,
		}
	} else {
		conf = conf.Clone()
		if conf.MinVersion == 0 {
			conf.MinVersion = tls.VersionTLS12
		}
	}

	if caFilePath != "" {
		bs, err := os.ReadFile(caFilePath)
		if err != nil {
			return nil, fmt.Errorf("tlsDialOption: failed to read %s: %v", caFilePath, err)
		}
		pool, err := x509.SystemCertPool()
		if pool == nil || err != nil {
			pool = x509.NewCertPool()
		}
		ok := pool.AppendCertsFromPEM(bs)
		if !ok {
			return nil, fmt.Errorf("tlsDialOption: problem with AppendCertsFromPEM from %s", caFilePath)
		}
		conf.RootCAs = pool
	}

	opt := ftp.DialWithTLS(conf)
	return &opt, nil
}

func (cc *client) Ping() error {
	if cc == nil {
		return errors.New("nil FTP client")
	}

	cc.mu.Lock()
	defer cc.mu.Unlock()

	conn, err := cc.connection()
	if err != nil {
		return fmt.Errorf("get connection for ping: %w", err)
	}

	err = conn.NoOp()
	if err != nil {
		return fmt.Errorf("ping: %w", err)
	}
	return nil
}

func (cc *client) Close() error {
	if cc == nil || cc.conn == nil {
		return nil
	}

	cc.mu.Lock()
	defer cc.mu.Unlock()

	conn, err := cc.connection()
	if err != nil {
		return fmt.Errorf("get connection for close: %w", err)
	}
	err = conn.Quit()
	if err != nil {
		return fmt.Errorf("close: %w", err)
	}
	return nil
}

// Open implements Client.
func (cc *client) Open(path string) (*File, error) {
	cc.mu.Lock()
	defer cc.mu.Unlock()

	conn, err := cc.connection()
	if err != nil {
		return nil, err
	}

	dir, filename := filepath.Split(path)
	if dir != "" {
		// Jump to previous directory after command is done
		wd, err := conn.CurrentDir()
		if err != nil {
			return nil, err
		}
		defer func(previous string) {
			// Return to our previous directory when initially called
			if cleanupErr := conn.ChangeDir(previous); cleanupErr != nil {
				err = fmt.Errorf("FTP: problem with readFiles: %w", cleanupErr)
			}
		}(wd)

		// Move into directory to run the command
		if err := conn.ChangeDir(dir); err != nil {
			return nil, err
		}
	}

	modTime, info := fileMetadata(conn, filename)

	resp, err := conn.Retr(filename)
	if err != nil {
		return nil, fmt.Errorf("retrieving %s failed: %w", path, err)
	}

	data, err := readResponse(resp)
	if err != nil {
		return nil, fmt.Errorf("reading %s failed: %w", path, err)
	}

	return &File{
		Filename: filepath.Base(path),
		Contents: data,
		ModTime:  modTime,
		fileinfo: info,
	}, nil
}

// Reader implements Client.
func (cc *client) Reader(path string) (*File, error) {
	cc.mu.Lock()
	defer cc.mu.Unlock()

	conn, err := cc.connection()
	if err != nil {
		return nil, err
	}

	file := &File{
		Filename: filepath.Base(path),
	}

	dir, filename := filepath.Split(path)
	if dir != "" {
		// Jump to previous directory after command is done
		wd, err := conn.CurrentDir()
		if err != nil {
			return nil, err
		}

		// On file Close move back to the directory we were previously in
		file.cleanup = func() error {
			err := conn.ChangeDir(wd)
			if err != nil {
				return fmt.Errorf("returning to %s failed: %w", wd, err)
			}
			return nil
		}

		// Move into directory to run the command
		if err := conn.ChangeDir(dir); err != nil {
			return nil, err
		}
	}

	file.ModTime, file.fileinfo = fileMetadata(conn, filename)

	resp, err := conn.Retr(filename)
	if err != nil {
		err = fmt.Errorf("retrieving %s failed: %w", path, err)
		if file.cleanup != nil {
			err = errors.Join(err, file.cleanup())
		}
		return nil, err
	}
	file.Contents = resp

	prev := file.cleanup
	file.cleanup = func() error {
		if resp != nil {
			if err := resp.Close(); err != nil {
				return fmt.Errorf("closing RETR %s response failed: %w", path, err)
			}
		}
		return prev()
	}

	return file, nil
}

func (cc *client) Delete(path string) error {
	cc.mu.Lock()
	defer cc.mu.Unlock()

	if path == "" || strings.HasSuffix(path, "/") {
		return fmt.Errorf("FTP client: invalid path %v", path)
	}

	conn, err := cc.connection()
	if err != nil {
		return fmt.Errorf("get connection for delete: %w", err)
	}

	err = conn.Delete(path)
	if err != nil && !isMissingFileDeleteError(err) {
		return fmt.Errorf("delete %s failed: %w", path, err)
	}
	return nil
}

// missingFileDeleteTexts are case-insensitive substrings that mean the server
// did not find the file during Delete.
//
// Current fsftp (goftp.io/server/v2 v2.0.3) replies to every failed DELE with
// "File delete failed. " and logs the cause only on the server. That text is
// not in this list, because it also covers permission errors and "not a file".
// Delete of a missing file still succeeds when the 550 reply includes one of
// these texts, including published fsftp v0.2.2.
var missingFileDeleteTexts = []string{
	"no such file",
	"no such file or directory",
	"not found",
	"does not exist",
}

func isMissingFileDeleteError(err error) bool {
	if err == nil {
		return false
	}
	msg := strings.ToLower(err.Error())
	for _, text := range missingFileDeleteTexts {
		if strings.Contains(msg, text) {
			return true
		}
	}
	return false
}

// errNilContents is returned by UploadFile when contents is nil.
var errNilContents = errors.New("ftp: nil contents")

// uploadFile saves the content of File at the given filename in the OutboundPath directory
//
// The File's contents will always be closed
func (cc *client) UploadFile(path string, contents io.ReadCloser) (err error) {
	if contents == nil {
		return errNilContents
	}
	defer contents.Close()

	cc.mu.Lock()
	defer cc.mu.Unlock()

	conn, err := cc.connection()
	if err != nil {
		return fmt.Errorf("getting connnection for upload: %w", err)
	}

	dir, filename := filepath.Split(path)
	if dir != "" {
		// Jump to previous directory after command is done
		wd, err := conn.CurrentDir()
		if err != nil {
			return fmt.Errorf("getting current dir for upload: %w", err)
		}
		defer func(previous string) {
			// Return to our previous directory when initially called
			if cleanupErr := conn.ChangeDir(previous); cleanupErr != nil {
				err = fmt.Errorf("FTP: problem uploading %s: %w", filename, cleanupErr)
			}
		}(wd)

		// Move into directory to run the command
		if err := conn.ChangeDir(dir); err != nil {
			return fmt.Errorf("change dir for upload: %w", err)
		}
	}

	// Write file contents into path
	// Take the base of f.Filename and our (out of band) OutboundPath to avoid accepting a write like '../../../../etc/passwd'.
	err = conn.Stor(filename, contents)
	if err != nil {
		return fmt.Errorf("upload %s (in %s) failed: %w", filename, dir, err)
	}
	return nil
}

// ListFiles will return the paths of files within dir. Paths are returned as locations from dir,
// so if dir is an absolute path the returned paths will be.
//
// Paths are matched in case-insensitive comparisons, but results are returned exactly as they
// appear on the server.
func (c *client) ListFiles(dir string) ([]string, error) {
	pattern := filepath.Clean(strings.TrimPrefix(dir, string(os.PathSeparator)))
	switch {
	case dir == "/":
		pattern = "*"
	case pattern == ".":
		if dir == "" {
			pattern = "*"
		} else {
			pattern = filepath.Join(dir, "*")
		}
	case pattern != "":
		pattern += "/*"
	}

	var filenames []string
	err := c.Walk(".", func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() {
			return nil
		}

		// Check if the server's path matches what we're searching for in a case-insensitive comparison.
		matches, err := filepath.Match(strings.ToLower(pattern), strings.ToLower(path))
		if matches && err == nil {
			// Return the path with exactly the case on the server.
			idx := strings.Index(strings.ToLower(path), strings.ToLower(strings.TrimSuffix(pattern, "*")))
			if idx > -1 {
				path = path[idx:]
				if strings.HasPrefix(dir, "/") && !strings.HasPrefix(path, "/") {
					path = "/" + path
				}
				filenames = append(filenames, path)
			} else {
				// Fallback to Go logic of presenting the path
				filenames = append(filenames, filepath.Join(dir, filepath.Base(path)))
			}
		}
		return err
	})
	if err != nil {
		return nil, fmt.Errorf("listing %s failed: %w", dir, err)
	}
	return filenames, nil
}

// Walk will traverse dir and call fs.WalkDirFunc on each entry.
//
// Follow the docs for fs.WalkDirFunc for details on traversal. Walk accepts fs.SkipDir to not process directories.
// If fn returns fs.SkipAll, Walk stops and returns nil.
//
// Walk holds the client lock while it calls fn. fn must not call methods on the
// same client, because that call waits for the lock and does not return.
func (cc *client) Walk(dir string, fn fs.WalkDirFunc) (err error) {
	cc.mu.Lock()
	defer cc.mu.Unlock()

	conn, err := cc.connection()
	if err != nil {
		return fmt.Errorf("get connection for walk: %w", err)
	}

	if dir != "" && dir != "." {
		// Jump to previous directory after command is done
		// Use = so err stays the named result. The deferred cleanup below
		// joins its error into that result.
		var wd string
		wd, err = conn.CurrentDir()
		if err != nil {
			return fmt.Errorf("current dir for walk: %w", err)
		}
		defer func(previous string) {
			// Return to our previous directory when initially called
			if cleanupErr := conn.ChangeDir(previous); cleanupErr != nil {
				// Join the cleanup error with the walk error, if there is one.
				err = errors.Join(err, fmt.Errorf("FTP: problem walking %s: %w", dir, cleanupErr))
			}
		}(wd)

		// Move into directory to run the command
		if err := conn.ChangeDir(dir); err != nil {
			return fmt.Errorf("change dir for walk: %w", err)
		}
	}

	// Setup a Walker for each file.
	//
	// When the client changed into dir, walk "." (the new current directory).
	// A relative dir would otherwise be resolved again below the new current
	// directory (dir/dir), and the walk would return no entries.
	root := dir
	changedDir := dir != "" && dir != "."
	if changedDir {
		root = "."
	}
	walker := conn.Walk(root)

	for walker.Next() {
		if err := walker.Err(); err != nil {
			return err
		}

		entry := Entry{
			fd: walker.Stat(),
		}
		if entry.fd == nil {
			continue
		}
		entryPath := walker.Path()
		if changedDir {
			// The walker returns paths below ".". Add dir as the prefix so
			// the paths keep the style of dir, as they do for absolute paths.
			entryPath = path.Join(dir, strings.TrimPrefix(entryPath, "./"))
		}
		err = fn(entryPath, entry, walker.Err())
		if err != nil {
			if err == fs.SkipDir {
				walker.SkipDir()
			} else if err == fs.SkipAll {
				// fs.WalkDirFunc: SkipAll stops the walk, and the walk returns nil.
				return nil
			} else {
				return fmt.Errorf("walking %s failed: %w", entryPath, err)
			}
		}
	}
	// Next returns false at the end of the walk, and also when it cannot list a
	// directory. Report that listing error instead of returning nil.
	if err := walker.Err(); err != nil {
		return fmt.Errorf("walking %s failed: %w", dir, err)
	}
	return nil
}

func fileMetadata(conn *ftp.ServerConn, name string) (time.Time, fs.FileInfo) {
	modTime := time.Now().UTC()
	if mt, err := conn.GetTime(name); err == nil && !mt.IsZero() {
		modTime = mt.UTC()
	}
	var size int64
	if n, err := conn.FileSize(name); err == nil {
		size = n
	}
	return modTime, fileInfo{
		name:    filepath.Base(name),
		size:    size,
		modTime: modTime,
	}
}

func readResponse(resp *ftp.Response) (io.ReadCloser, error) {
	defer resp.Close()

	var buf bytes.Buffer
	n, err := io.Copy(&buf, bufio.NewReader(resp))
	// If there was nothing downloaded and no error then assume it's a directory.
	//
	// The FTP client doesn't have a STAT command, so we can't quite ensure this
	// was a directory.
	//
	// See https://github.com/moovfinancial/paygate/issues/494
	if n == 0 && err == nil {
		return io.NopCloser(&buf), nil
	}
	if err != nil {
		return nil, fmt.Errorf("n=%d error=%v", n, err)
	}
	return io.NopCloser(&buf), nil
}
