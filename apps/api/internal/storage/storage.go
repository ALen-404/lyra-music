// Package storage keeps generated audio. Two backends implement the same small
// interface: the local filesystem, which is the default and needs nothing
// installed, and any S3-compatible bucket for deployments that have outgrown a
// single disk.
//
// The filesystem is the default because the alternative was requiring a MinIO
// server: an archived, AGPL-3.0 project pinned a year behind its final release,
// mandatory inside an Apache-2.0 product, to provide an S3 API that a
// single-node self-host never needed. See docs/adr/0006.
package storage

import (
	"context"
	"errors"
	"io"
)

// ErrNotFound is returned by Open when the key does not exist.
var ErrNotFound = errors.New("object not found")

// Object is a readable stored object. Callers must close Body.
type Object struct {
	Body        io.ReadCloser
	Size        int64
	ContentType string
}

// Backend stores and retrieves audio by key. Keys are opaque, slash-separated
// paths chosen by Lyra ("generations/<uuid>.wav"); a backend must treat them as
// identifiers, not as instructions to traverse anything.
type Backend interface {
	// Put stores an object. Pass size = -1 when the length is unknown, which is
	// the normal case for a provider download without Content-Length.
	Put(ctx context.Context, key string, r io.Reader, size int64, contentType string) error

	// Open streams an object back out, returning ErrNotFound if the key is absent.
	Open(ctx context.Context, key string) (*Object, error)

	// Delete removes an object. A key that is already gone is not an error:
	// deletion should be idempotent, since the caller's goal is absence.
	Delete(ctx context.Context, key string) error

	// UsedBytes reports how much space stored objects occupy, so the UI can
	// show a number rather than leaving the operator to guess.
	UsedBytes(ctx context.Context) (int64, error)

	// Describe reports where this backend keeps things, for start-up logs.
	Describe() string
}
