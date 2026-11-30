// Package objectstore implements the photo storage on an S3-compatible object
// store (Garage in development).
package objectstore

import (
	"context"
	"errors"
	"fmt"
	"io"
	nethttp "net/http"
	"time"

	"github.com/aws/aws-sdk-go-v2/aws"
	awshttp "github.com/aws/aws-sdk-go-v2/aws/transport/http"
	"github.com/aws/aws-sdk-go-v2/credentials"
	"github.com/aws/aws-sdk-go-v2/service/s3"
	"github.com/aws/aws-sdk-go-v2/service/s3/types"

	"github.com/traily-org/server/internal/domain/photo"
)

// Config holds the connection settings of the object store.
type Config struct {
	// Endpoint is the URL the API reaches the store at, e.g.
	// http://garage:3900.
	Endpoint string
	// PublicEndpoint is the URL clients reach the store at. Presigned URLs
	// point to it, so it must be reachable from the mobile app.
	PublicEndpoint string
	Region         string
	Bucket         string
	AccessKey      string
	SecretKey      string
}

// Store is the S3 implementation of photo.Storage.
type Store struct {
	client  *s3.Client
	presign *s3.PresignClient
	bucket  string
}

// New returns a Store for cfg. It does not contact the store.
func New(cfg Config) *Store {
	return &Store{
		client:  s3.New(clientOptions(cfg, cfg.Endpoint)),
		presign: s3.NewPresignClient(s3.New(clientOptions(cfg, cfg.PublicEndpoint))),
		bucket:  cfg.Bucket,
	}
}

func clientOptions(cfg Config, endpoint string) s3.Options {
	return s3.Options{
		Region:       cfg.Region,
		BaseEndpoint: aws.String(endpoint),
		// Garage serves buckets under the path, not as subdomains.
		UsePathStyle: true,
		Credentials:  credentials.NewStaticCredentialsProvider(cfg.AccessKey, cfg.SecretKey, ""),
		// Recent SDKs add checksum parameters to every upload by default. A
		// presigned URL would then require the client to send a checksum it
		// cannot compute in advance.
		RequestChecksumCalculation: aws.RequestChecksumCalculationWhenRequired,
		ResponseChecksumValidation: aws.ResponseChecksumValidationWhenRequired,
	}
}

// PresignUpload returns a PUT request uploading exactly sizeBytes bytes of
// media type contentType under key. The size and media type are signed: the
// store refuses a request that changes them.
func (s *Store) PresignUpload(ctx context.Context, key string, contentType photo.ContentType, sizeBytes int64, ttl time.Duration) (photo.Upload, error) {
	req, err := s.presign.PresignPutObject(ctx, &s3.PutObjectInput{
		Bucket:        aws.String(s.bucket),
		Key:           aws.String(key),
		ContentType:   aws.String(string(contentType)),
		ContentLength: aws.Int64(sizeBytes),
	}, s3.WithPresignExpires(ttl))
	if err != nil {
		return photo.Upload{}, fmt.Errorf("presign upload of %s: %w", key, err)
	}

	headers := make(map[string]string, len(req.SignedHeader))
	for name := range req.SignedHeader {
		// HTTP clients set Host from the URL themselves.
		if name != "Host" {
			headers[name] = req.SignedHeader.Get(name)
		}
	}

	return photo.Upload{
		Method:    req.Method,
		URL:       req.URL,
		Headers:   headers,
		ExpiresAt: time.Now().Add(ttl).UTC(),
	}, nil
}

// Stat describes the object stored under key, or returns
// photo.ErrObjectNotFound.
func (s *Store) Stat(ctx context.Context, key string) (photo.Object, error) {
	out, err := s.client.HeadObject(ctx, &s3.HeadObjectInput{
		Bucket: aws.String(s.bucket),
		Key:    aws.String(key),
	})
	if err != nil {
		var respErr *awshttp.ResponseError
		if errors.As(err, &respErr) && respErr.HTTPStatusCode() == nethttp.StatusNotFound {
			return photo.Object{}, photo.ErrObjectNotFound
		}
		return photo.Object{}, fmt.Errorf("stat %s: %w", key, err)
	}

	return photo.Object{
		SizeBytes:   aws.ToInt64(out.ContentLength),
		ContentType: aws.ToString(out.ContentType),
	}, nil
}

// Open returns the content of the object stored under key, or
// photo.ErrObjectNotFound. The caller closes it.
func (s *Store) Open(ctx context.Context, key string) (io.ReadCloser, error) {
	out, err := s.client.GetObject(ctx, &s3.GetObjectInput{
		Bucket: aws.String(s.bucket),
		Key:    aws.String(key),
	})
	if err != nil {
		var respErr *awshttp.ResponseError
		if errors.As(err, &respErr) && respErr.HTTPStatusCode() == nethttp.StatusNotFound {
			return nil, photo.ErrObjectNotFound
		}
		return nil, fmt.Errorf("open %s: %w", key, err)
	}

	return out.Body, nil
}

// AllowBrowserUploads lets the given browser origins send files with the
// presigned URLs (web build of the app, in development). It replaces the
// bucket CORS rules, so calling it at every start is harmless.
func (s *Store) AllowBrowserUploads(ctx context.Context, origins []string) error {
	_, err := s.client.PutBucketCors(ctx, &s3.PutBucketCorsInput{
		Bucket: aws.String(s.bucket),
		CORSConfiguration: &types.CORSConfiguration{CORSRules: []types.CORSRule{{
			AllowedOrigins: origins,
			AllowedMethods: []string{nethttp.MethodPut},
			AllowedHeaders: []string{"*"},
			MaxAgeSeconds:  aws.Int32(600),
		}}},
	})
	if err != nil {
		return fmt.Errorf("put bucket cors: %w", err)
	}

	return nil
}

// Delete removes the object stored under key. S3 answers a delete of a
// missing key with success, so deleting twice is not an error.
func (s *Store) Delete(ctx context.Context, key string) error {
	_, err := s.client.DeleteObject(ctx, &s3.DeleteObjectInput{
		Bucket: aws.String(s.bucket),
		Key:    aws.String(key),
	})
	if err != nil {
		return fmt.Errorf("delete %s: %w", key, err)
	}
	return nil
}

// WalkObjects calls fn with the objects whose key starts with prefix, one
// page (up to 1,000 objects) at a time, and stops at the first error fn
// returns.
func (s *Store) WalkObjects(ctx context.Context, prefix string, fn func(objects []photo.StoredObject) error) error {
	pages := s3.NewListObjectsV2Paginator(s.client, &s3.ListObjectsV2Input{
		Bucket: aws.String(s.bucket),
		Prefix: aws.String(prefix),
	})
	for pages.HasMorePages() {
		page, err := pages.NextPage(ctx)
		if err != nil {
			return fmt.Errorf("list %s: %w", prefix, err)
		}
		if len(page.Contents) == 0 {
			continue
		}
		objects := make([]photo.StoredObject, len(page.Contents))
		for i, obj := range page.Contents {
			objects[i] = photo.StoredObject{Key: aws.ToString(obj.Key), LastModified: aws.ToTime(obj.LastModified)}
		}
		if err := fn(objects); err != nil {
			return err
		}
	}
	return nil
}
