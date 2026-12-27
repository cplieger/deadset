package proto

import (
	"fmt"
	"io"
	"io/fs"

	"github.com/cplieger/deadset/v2/internal/vocab"
	"github.com/cplieger/go/filesafe"
)

// ReadSource is the bytes of the regular file name in fsys, refused past
// [vocab.SourceMaxBytes] with an error wrapping [filesafe.ErrFileTooLarge].
func ReadSource(fsys fs.FS, name string) ([]byte, error) {
	f, err := fsys.Open(name)
	if err != nil {
		return nil, err
	}
	defer func() { _ = f.Close() }()
	info, err := f.Stat()
	if err != nil {
		return nil, err
	}
	if !info.Mode().IsRegular() {
		return nil, fmt.Errorf("%w: %s", filesafe.ErrNotRegular, name)
	}
	src, err := io.ReadAll(io.LimitReader(f, vocab.SourceMaxBytes+1))
	if err != nil {
		return nil, err
	}
	if int64(len(src)) > vocab.SourceMaxBytes {
		return nil, fmt.Errorf("%w: %s is larger than %d bytes", filesafe.ErrFileTooLarge, name, vocab.SourceMaxBytes)
	}
	return src, nil
}
