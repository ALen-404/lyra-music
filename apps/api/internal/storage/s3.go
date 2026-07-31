package storage

import (
	"context"
	"fmt"
	"io"
	"time"

	"github.com/minio/minio-go/v7"
	"github.com/minio/minio-go/v7/pkg/credentials"
)

// S3 stores objects in any S3-compatible bucket: AWS, R2, B2, or a MinIO server
// somebody already runs. Optional — the filesystem backend is the default.
//
// minio-go is the Apache-2.0 client library. It is a different project from the
// MinIO server, which is archived and AGPL-3.0, and is unaffected by that.
type S3 struct {
	client *minio.Client
	bucket string
}

type S3Config struct {
	Endpoint  string
	AccessKey string
	SecretKey string
	Bucket    string
	UseSSL    bool
}

func NewS3(ctx context.Context, cfg S3Config) (*S3, error) {
	client, err := minio.New(cfg.Endpoint, &minio.Options{
		Creds:  credentials.NewStaticV4(cfg.AccessKey, cfg.SecretKey, ""),
		Secure: cfg.UseSSL,
	})
	if err != nil {
		return nil, fmt.Errorf("init object storage client: %w", err)
	}

	if err := ensureBucket(ctx, client, cfg.Bucket); err != nil {
		return nil, err
	}
	return &S3{client: client, bucket: cfg.Bucket}, nil
}

func (s *S3) Describe() string { return "s3 bucket " + s.bucket }

// ensureBucket creates the bucket on first boot so nothing has to be done by
// hand. Retried because MinIO reports healthy before its IAM subsystem accepts
// calls, and a start-up race would otherwise kill the API on a first run.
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
		if err := client.MakeBucket(ctx, bucket, minio.MakeBucketOptions{}); err != nil {
			// A concurrent replica may have won the race.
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

func (s *S3) Put(ctx context.Context, key string, r io.Reader, size int64, contentType string) error {
	_, err := s.client.PutObject(ctx, s.bucket, key, r, size,
		minio.PutObjectOptions{ContentType: contentType})
	if err != nil {
		return fmt.Errorf("upload %q: %w", key, err)
	}
	return nil
}

// Open streams an object back out.
//
// Why the API proxies these bytes rather than handing the browser a presigned
// URL: inside Compose the signature covers the internal endpoint, which the
// browser cannot resolve, and rewriting the host invalidates SigV4 because Host
// is signed. See docs/adr/0003.
func (s *S3) Open(ctx context.Context, key string) (*Object, error) {
	obj, err := s.client.GetObject(ctx, s.bucket, key, minio.GetObjectOptions{})
	if err != nil {
		return nil, fmt.Errorf("open %q: %w", key, err)
	}
	// GetObject is lazy: Stat is the first call that reports a missing key, so
	// do it here rather than surfacing the error mid-stream.
	info, err := obj.Stat()
	if err != nil {
		obj.Close()
		if minio.ToErrorResponse(err).StatusCode == 404 {
			return nil, fmt.Errorf("%q: %w", key, ErrNotFound)
		}
		return nil, fmt.Errorf("stat %q: %w", key, err)
	}
	return &Object{Body: obj, Size: info.Size, ContentType: info.ContentType}, nil
}

func (s *S3) Delete(ctx context.Context, key string) error {
	err := s.client.RemoveObject(ctx, s.bucket, key, minio.RemoveObjectOptions{})
	if err != nil && minio.ToErrorResponse(err).StatusCode != 404 {
		return fmt.Errorf("delete %q: %w", key, err)
	}
	return nil
}

func (s *S3) UsedBytes(ctx context.Context) (int64, error) {
	var total int64
	for obj := range s.client.ListObjects(ctx, s.bucket, minio.ListObjectsOptions{Recursive: true}) {
		if obj.Err != nil {
			return 0, fmt.Errorf("measure bucket: %w", obj.Err)
		}
		total += obj.Size
	}
	return total, nil
}
