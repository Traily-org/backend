// Package objectstorage stores files in an S3-compatible object storage
// (Garage in development). It only speaks the S3 API, so the server behind it
// can be swapped without code changes.
package objectstorage

import (
	"context"
	"errors"
	"fmt"
	"io"
	"time"

	"github.com/aws/aws-sdk-go-v2/aws"
	"github.com/aws/aws-sdk-go-v2/credentials"
	"github.com/aws/aws-sdk-go-v2/service/s3"
	"github.com/aws/aws-sdk-go-v2/service/s3/types"

	"github.com/traily-org/server/internal/pkg/apperror"
)

// Config is the connection to the object storage.
type Config struct {
	// Endpoint is the URL the API uses to reach the storage.
	Endpoint string
	// PublicEndpoint is the URL the mobile app uses: presigned URLs are
	// signed for this host. Empty means Endpoint.
	PublicEndpoint  string
	Region          string
	Bucket          string
	AccessKeyID     string
	SecretAccessKey string
}

// S3 is a photo.Storage backed by an S3 bucket.
type S3 struct {
	client    *s3.Client
	presigner *s3.PresignClient
	bucket    string
}

// New returns an S3 storage. Path-style addressing is used because local
// servers such as Garage have no wildcard DNS for bucket subdomains.
func New(cfg Config) *S3 {
	publicEndpoint := cfg.PublicEndpoint
	if publicEndpoint == "" {
		publicEndpoint = cfg.Endpoint
	}
	awsCfg := aws.Config{
		Region:      cfg.Region,
		Credentials: credentials.NewStaticCredentialsProvider(cfg.AccessKeyID, cfg.SecretAccessKey, ""),
	}
	client := func(endpoint string) *s3.Client {
		return s3.NewFromConfig(awsCfg, func(o *s3.Options) {
			o.BaseEndpoint = aws.String(endpoint)
			o.UsePathStyle = true
		})
	}

	return &S3{
		client:    client(cfg.Endpoint),
		presigner: s3.NewPresignClient(client(publicEndpoint)),
		bucket:    cfg.Bucket,
	}
}

// PresignUpload returns a URL accepting one PUT of exactly size bytes at key.
// The size is part of the signature, so a larger file is refused by the
// storage itself.
func (s *S3) PresignUpload(ctx context.Context, key string, size int64, ttl time.Duration) (string, error) {
	req, err := s.presigner.PresignPutObject(ctx, &s3.PutObjectInput{
		Bucket:        aws.String(s.bucket),
		Key:           aws.String(key),
		ContentLength: aws.Int64(size),
	}, s3.WithPresignExpires(ttl))
	if err != nil {
		return "", apperror.Internal(fmt.Errorf("presign upload of %q: %w", key, err))
	}
	return req.URL, nil
}

// Open returns the content of the object stored at key. The caller closes it.
func (s *S3) Open(ctx context.Context, key string) (io.ReadCloser, error) {
	out, err := s.client.GetObject(ctx, &s3.GetObjectInput{
		Bucket: aws.String(s.bucket),
		Key:    aws.String(key),
	})
	if err != nil {
		return nil, apperror.Internal(fmt.Errorf("get object %q: %w", key, err))
	}
	return out.Body, nil
}

// AllowBrowserUploads lets the given browser origins PUT files with the
// presigned URLs (web build in development). It replaces the bucket CORS
// rules, so calling it at every start is harmless.
func (s *S3) AllowBrowserUploads(ctx context.Context, origins []string) error {
	_, err := s.client.PutBucketCors(ctx, &s3.PutBucketCorsInput{
		Bucket: aws.String(s.bucket),
		CORSConfiguration: &types.CORSConfiguration{CORSRules: []types.CORSRule{{
			AllowedOrigins: origins,
			AllowedMethods: []string{"PUT"},
			AllowedHeaders: []string{"*"},
			MaxAgeSeconds:  aws.Int32(600),
		}}},
	})
	if err != nil {
		return fmt.Errorf("put bucket cors: %w", err)
	}
	return nil
}

// Exists reports whether an object is stored at key.
func (s *S3) Exists(ctx context.Context, key string) (bool, error) {
	_, err := s.client.HeadObject(ctx, &s3.HeadObjectInput{
		Bucket: aws.String(s.bucket),
		Key:    aws.String(key),
	})
	var notFound *types.NotFound
	switch {
	case err == nil:
		return true, nil
	case errors.As(err, &notFound):
		return false, nil
	default:
		return false, apperror.Internal(fmt.Errorf("head object %q: %w", key, err))
	}
}
