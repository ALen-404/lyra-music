// Package storage puts generated audio in any S3-compatible bucket. The
// default self-host uses MinIO; pointing S3_ENDPOINT at AWS, R2, or B2 needs no
// code change.
package storage

import (
	"context"
	"fmt"
	"io"
	"time"

	"github.com/minio/minio-go/v7"
	"github.com/minio/minio-go/v7/pkg/credentials"
)

type Storage struct {
	client *minio.Client
	bucket string
}

func New(ctx context.Context, endpoint, accessKey, secretKey, bucket string, useSSL bool) (*Storage, error) {
	client, err := minio.New(endpoint, &minio.Options{
		Creds:  credentials.NewStaticV4(accessKey, secretKey, ""),
		Secure: useSSL,
	})
	if err != nil {
		return nil, fmt.Errorf("init object storage client: %w", err)
	}

	// Create the bucket on first boot so `docker compose up` needs no manual step.
	//
	// Retried because MinIO reports healthy before its IAM subsystem finishes
	// initialising, so a Compose start-up race would otherwise kill the API on
	// the very first run — exactly the experience a self-host project cannot
	// afford.
	if err := ensureBucket(ctx, client, bucket); err != nil {
		return nil, err
	}

	return &Storage{client: client, bucket: bucket}, nil
}

func ensureBucket(ctx context.Context, client *minio.Client, bucket string) error {
	const attempts = 12
	var lastErr error

	for i := 0; i < attempts; i++ {
		if i > 0 {
			select {
			case <-ctx.Done():
				return ctx.Err()
			case <-time.After(time.Second):
			}
		}

		exists, err := client.BucketExists(ctx, bucket)
		if err != nil {
			lastErr = fmt.Errorf("check bucket %q: %w", bucket, err)
			continue
		}
		if exists {
			return nil
		}
		// A concurrent replica may have won the race; treat "already owned" as success.
		if err := client.MakeBucket(ctx, bucket, minio.MakeBucketOptions{}); err != nil {
			if minio.ToErrorResponse(err).Code == "BucketAlreadyOwnedByYou" {
				return nil
			}
			lastErr = fmt.Errorf("create bucket %q: %w", bucket, err)
			continue
		}
		return nil
	}

	return fmt.Errorf("object storage not ready after %d attempts: %w", attempts, lastErr)
}

// Put streams an object into the bucket. Pass size = -1 when the length is
// unknown (a chunked provider download), and the client buffers in parts.
func (s *Storage) Put(ctx context.Context, key string, r io.Reader, size int64, contentType string) error {
	_, err := s.client.PutObject(ctx, s.bucket, key, r, size,
		minio.PutObjectOptions{ContentType: contentType})
	if err != nil {
		return fmt.Errorf("upload %q: %w", key, err)
	}
	return nil
}

// Object is a readable stored object. Callers must close Body.
type Object struct {
	Body        io.ReadCloser
	Size        int64
	ContentType string
}

// Open streams an object back out.
//
// Why proxy instead of handing the browser a presigned URL: inside Compose the
// API signs against the internal endpoint (minio:9000), which the browser
// cannot resolve — and rewriting the host breaks the SigV4 signature, since
// Host is part of the signed payload. Proxying costs a little bandwidth and
// makes `docker compose up` work with no networking caveats. Deployments
// fronted by a real S3 endpoint can switch to presigning later.
func (s *Storage) Open(ctx context.Context, key string) (*Object, error) {
	obj, err := s.client.GetObject(ctx, s.bucket, key, minio.GetObjectOptions{})
	if err != nil {
		return nil, fmt.Errorf("open %q: %w", key, err)
	}
	// GetObject is lazy: Stat is the first call that actually reports a missing
	// key, so do it here rather than surfacing the error mid-stream.
	info, err := obj.Stat()
	if err != nil {
		obj.Close()
		return nil, fmt.Errorf("stat %q: %w", key, err)
	}
	return &Object{Body: obj, Size: info.Size, ContentType: info.ContentType}, nil
}
