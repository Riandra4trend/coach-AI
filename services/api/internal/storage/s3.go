package storage

import (
	"archive/zip"
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"path/filepath"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/football-coach-ai/api/internal/apperr"
	"github.com/football-coach-ai/api/internal/config"
	"github.com/football-coach-ai/api/internal/messages"
	"github.com/minio/minio-go/v7"
	"github.com/minio/minio-go/v7/pkg/credentials"
)

// MaxUpload bounds what a coach can send over HTTP. MaxImport bounds the trusted platform
// importer, whose official manuals can be larger; stored originals are read up to the larger
// bound so the worker can index either.
const (
	MaxUpload = 20 << 20
	MaxImport = 100 << 20
)

// CodeUnconfigured tells the web app uploads are switched off on this server. Which S3 setting is
// missing is named in the startup log (config.Gaps), not to the coach.
const CodeUnconfigured = "storage_unconfigured"

var ErrUnavailable = apperr.Coded(apperr.KindUnavailable, CodeUnconfigured, messages.StorageUnconfigured)

type S3 struct {
	client *minio.Client
	bucket string
}

func New(ctx context.Context, cfg config.Config) (*S3, error) {
	if cfg.S3Endpoint == "" || cfg.S3Bucket == "" || cfg.S3AccessKey == "" || cfg.S3SecretKey == "" {
		return nil, nil
	}
	c, err := minio.New(cfg.S3Endpoint, &minio.Options{Creds: credentials.NewStaticV4(cfg.S3AccessKey, cfg.S3SecretKey, ""), Secure: cfg.S3UseSSL})
	if err != nil {
		return nil, err
	}
	// The bucket is created once on startup so a fresh environment can accept uploads.
	setup, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	exists, err := c.BucketExists(setup, cfg.S3Bucket)
	if err != nil {
		return nil, fmt.Errorf("object storage is unreachable at %s: %w", cfg.S3Endpoint, err)
	}
	if !exists {
		if err = c.MakeBucket(setup, cfg.S3Bucket, minio.MakeBucketOptions{}); err != nil {
			return nil, fmt.Errorf("could not create bucket %s: %w", cfg.S3Bucket, err)
		}
	}
	return &S3{c, cfg.S3Bucket}, nil
}
func (s *S3) Put(ctx context.Context, key, kind string, data []byte) error {
	if s == nil {
		return ErrUnavailable
	}
	_, err := s.client.PutObject(ctx, s.bucket, key, bytes.NewReader(data), int64(len(data)), minio.PutObjectOptions{ContentType: kind})
	return err
}
func (s *S3) Get(ctx context.Context, key string) ([]byte, error) {
	if s == nil {
		return nil, ErrUnavailable
	}
	o, err := s.client.GetObject(ctx, s.bucket, key, minio.GetObjectOptions{})
	if err != nil {
		return nil, err
	}
	defer o.Close()
	b, err := io.ReadAll(io.LimitReader(o, MaxImport+1))
	if len(b) > MaxImport {
		return nil, fmt.Errorf("stored original exceeds the %d MiB limit", MaxImport>>20)
	}
	return b, err
}
func (s *S3) Delete(ctx context.Context, key string) error {
	if s == nil {
		return ErrUnavailable
	}
	return s.client.RemoveObject(ctx, s.bucket, key, minio.RemoveObjectOptions{})
}

// ValidateUpload checks a coach's HTTP upload and returns its content type.
func ValidateUpload(name string, data []byte) (string, error) { return validate(name, data, MaxUpload) }

// ValidateImport applies the same type and signature rules to a platform import, whose
// provenance is already pinned by a manifest checksum, with the larger import bound.
func ValidateImport(name string, data []byte) (string, error) { return validate(name, data, MaxImport) }

func validate(name string, data []byte, limit int) (string, error) {
	if len(data) == 0 || len(data) > limit {
		return "", fmt.Errorf(messages.UploadSize, limit>>20)
	}
	switch strings.ToLower(filepath.Ext(name)) {
	case ".pdf":
		if !bytes.HasPrefix(data, []byte("%PDF-")) {
			return "", errors.New(messages.UploadPDFSignature)
		}
		return "application/pdf", nil
	case ".docx":
		if !bytes.HasPrefix(data, []byte{'P', 'K', 3, 4}) {
			return "", errors.New(messages.UploadDOCXSignature)
		}
		z, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
		if err != nil {
			return "", errors.New(messages.UploadDOCXInvalid)
		}
		found, types := false, false
		var expanded uint64
		if len(z.File) > 2000 {
			return "", errors.New(messages.UploadDOCXEntries)
		}
		for _, f := range z.File {
			expanded += f.UncompressedSize64
			if expanded > 64<<20 {
				return "", errors.New(messages.UploadDOCXExpanded)
			}
			if f.Name == "word/document.xml" {
				found = true
			}
			if f.Name == "[Content_Types].xml" {
				types = true
			}
		}
		if !found || !types {
			return "", errors.New(messages.UploadNotDOCX)
		}
		return "application/vnd.openxmlformats-officedocument.wordprocessingml.document", nil
	case ".txt", ".md", ".html", ".htm":
		if !utf8.Valid(data) || bytes.ContainsRune(data, 0) {
			return "", errors.New(messages.UploadTextEncoding)
		}
		if strings.EqualFold(filepath.Ext(name), ".html") || strings.EqualFold(filepath.Ext(name), ".htm") {
			return "text/html", nil
		}
		return "text/plain", nil
	default:
		return "", errors.New(messages.UploadAllowedTypes)
	}
}
