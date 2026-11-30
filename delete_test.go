// Copyright 2026 The Moov Authors
// Use of this source code is governed by an Apache License
// license that can be found in the LICENSE file.

package go_ftp

import (
	"errors"
	"fmt"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestIsMissingFileDeleteError(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name string
		err  error
		want bool
	}{
		{name: "nil", err: nil, want: false},
		{name: "no such file", err: errors.New(`550 "no such file"`), want: true},
		{name: "no such file or directory", err: errors.New(`550 "no such file or directory"`), want: true},
		{name: "NO SUCH FILE OR DIRECTORY", err: errors.New(`550 "NO SUCH FILE OR DIRECTORY"`), want: true},
		{name: "No Such File", err: errors.New(`550 "No Such File"`), want: true},
		{name: "not found", err: errors.New(`550 "file not found"`), want: true},
		{name: "NOT FOUND", err: errors.New(`550 "NOT FOUND"`), want: true},
		{name: "does not exist", err: errors.New(`550 "file does not exist"`), want: true},
		{name: "Does Not Exist", err: errors.New(`550 "Does Not Exist"`), want: true},
		{
			name: "current fsftp",
			err:  errors.New(`550 "File delete failed. "`),
			want: false,
		},
		{
			name: "current fsftp lowercase",
			err:  errors.New(`550 "file delete failed. "`),
			want: false,
		},
		{
			name: "published fsftp v0.2.2",
			err:  errors.New(`550 "File delete failed: lstat /data/missing.txt: no such file or directory"`),
			want: true,
		},
		{
			name: "wrapped no such file",
			err:  fmt.Errorf("delete missing.txt failed: %w", errors.New(`550 "no such file"`)),
			want: true,
		},
		{name: "permission denied", err: errors.New(`550 "Permission denied"`), want: false},
		{name: "PERMISSION DENIED", err: errors.New(`550 "PERMISSION DENIED"`), want: false},
		{name: "access denied", err: errors.New(`550 "Access denied"`), want: false},
		{
			name: "old fsftp permission denied",
			err:  errors.New(`550 "File delete failed: permission denied"`),
			want: false,
		},
		{
			name: "file delete failed without period",
			err:  errors.New(`550 "File delete failed"`),
			want: false,
		},
		{name: "delete operation failed", err: errors.New(`550 "Delete operation failed."`), want: false},
		{name: "not a file", err: errors.New(`550 "Not a file"`), want: false},
		{name: "file unavailable", err: errors.New(`550 "File unavailable"`), want: false},
		{name: "only 550", err: errors.New("550"), want: false},
		{name: "connection refused", err: errors.New("ftp connect: dial tcp 127.0.0.1:2121: connect: connection refused"), want: false},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			require.Equal(t, tt.want, isMissingFileDeleteError(tt.err))
		})
	}
}
