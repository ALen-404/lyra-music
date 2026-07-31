package storage

import (
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"mime"
	"os"
	"path/filepath"
	"strings"
)

// FS stores objects as files under Root. This is the default backend: it needs
// no extra service, no credentials, and no network, which is what lets the
// default self-host be one stateful service instead of two.
type FS struct {
	Root string
}

func NewFS(root string) (*FS, error) {
	if root == "" {
		return nil, fmt.Errorf("storage root is required")
	}
	abs, err := filepath.Abs(root)
	if err != nil {
		return nil, fmt.Errorf("resolve storage root: %w", err)
	}
	if err := os.MkdirAll(abs, 0o750); err != nil {
		return nil, fmt.Errorf("create storage root %q: %w", abs, err)
	}
	return &FS{Root: abs}, nil
}

func (f *FS) Describe() string { return "filesystem " + f.Root }

// resolve maps an object key to a path inside Root, refusing anything that
// would escape it. Lyra only ever generates keys itself, but a storage backend
// that trusts its caller is one refactor away from being a traversal bug.
func (f *FS) resolve(key string) (string, error) {
	if key == "" {
		return "", fmt.Errorf("empty object key")
	}
	cleaned := filepath.Clean("/" + filepath.FromSlash(key))
	full := filepath.Join(f.Root, cleaned)

	// Join+Clean already neutralises "..", but verify rather than trust it.
	if full != f.Root && !strings.HasPrefix(full, f.Root+string(os.PathSeparator)) {
		return "", fmt.Errorf("object key %q escapes the storage root", key)
	}
	return full, nil
}

func (f *FS) Put(ctx context.Context, key string, r io.Reader, _ int64, contentType string) error {
	full, err := f.resolve(key)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(full), 0o750); err != nil {
		return fmt.Errorf("create object directory: %w", err)
	}

	// Write to a temporary file and rename, so a crash mid-write cannot leave a
	// truncated object that later looks like a successful generation.
	tmp, err := os.CreateTemp(filepath.Dir(full), ".partial-*")
	if err != nil {
		return fmt.Errorf("create temp object: %w", err)
	}
	tmpName := tmp.Name()
	defer func() {
		tmp.Close()
		os.Remove(tmpName) // no-op once the rename has succeeded
	}()

	if _, err := io.Copy(tmp, r); err != nil {
		return fmt.Errorf("write object %q: %w", key, err)
	}
	if err := tmp.Sync(); err != nil {
		return fmt.Errorf("sync object %q: %w", key, err)
	}
	if err := tmp.Close(); err != nil {
		return fmt.Errorf("close object %q: %w", key, err)
	}
	if err := os.Chmod(tmpName, 0o640); err != nil {
		return fmt.Errorf("chmod object %q: %w", key, err)
	}
	if err := os.Rename(tmpName, full); err != nil {
		return fmt.Errorf("commit object %q: %w", key, err)
	}

	// contentType is not stored: it is recoverable from the extension, and a
	// sidecar file per object would double the inode count for one string.
	_ = contentType
	return nil
}

func (f *FS) Open(ctx context.Context, key string) (*Object, error) {
	full, err := f.resolve(key)
	if err != nil {
		return nil, err
	}

	file, err := os.Open(full)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, fmt.Errorf("%q: %w", key, ErrNotFound)
	}
	if err != nil {
		return nil, fmt.Errorf("open object %q: %w", key, err)
	}

	info, err := file.Stat()
	if err != nil {
		file.Close()
		return nil, fmt.Errorf("stat object %q: %w", key, err)
	}

	ct := mime.TypeByExtension(filepath.Ext(full))
	if ct == "" {
		ct = "application/octet-stream"
	}

	return &Object{Body: file, Size: info.Size(), ContentType: ct}, nil
}

func (f *FS) Delete(ctx context.Context, key string) error {
	full, err := f.resolve(key)
	if err != nil {
		return err
	}
	if err := os.Remove(full); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return fmt.Errorf("delete object %q: %w", key, err)
	}
	return nil
}

func (f *FS) UsedBytes(ctx context.Context) (int64, error) {
	var total int64
	err := filepath.WalkDir(f.Root, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if ctx.Err() != nil {
			return ctx.Err()
		}
		if d.IsDir() {
			return nil
		}
		info, err := d.Info()
		if err != nil {
			// A file deleted mid-walk is not a failure of the walk.
			if errors.Is(err, fs.ErrNotExist) {
				return nil
			}
			return err
		}
		total += info.Size()
		return nil
	})
	if err != nil {
		return 0, fmt.Errorf("measure storage: %w", err)
	}
	return total, nil
}
