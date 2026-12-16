package storage

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"strings"
	"time"

	"github.com/minio/minio-go/v7"
	"github.com/minio/minio-go/v7/pkg/credentials"
)

const region = "us-east-1"

const maxTextSize = 16 << 20

type Config struct {
	Endpoint       string
	PublicEndpoint string
	AccessKey      string
	SecretKey      string
	UseSSL         bool

	BucketRecordings  string
	BucketTranscripts string
	BucketProtocols   string
}

type Store struct {
	cfg    Config
	client *minio.Client
	signer *minio.Client
}

func New(ctx context.Context, cfg Config) (*Store, error) {
	if cfg.Endpoint == "" || cfg.AccessKey == "" || cfg.SecretKey == "" {
		return nil, errors.New("storage: MINIO_ENDPOINT, MINIO_ROOT_USER and MINIO_ROOT_PASSWORD are required")
	}
	if cfg.PublicEndpoint == "" {
		cfg.PublicEndpoint = cfg.Endpoint
	}
	cfg.PublicEndpoint = trimScheme(cfg.PublicEndpoint)
	cfg.Endpoint = trimScheme(cfg.Endpoint)
	for _, b := range []*string{&cfg.BucketRecordings, &cfg.BucketTranscripts, &cfg.BucketProtocols} {
		if *b == "" {
			return nil, errors.New("storage: bucket name is empty")
		}
	}

	opts := func() *minio.Options {
		return &minio.Options{
			Creds:  credentials.NewStaticV4(cfg.AccessKey, cfg.SecretKey, ""),
			Secure: cfg.UseSSL,
			Region: region,
		}
	}
	client, err := minio.New(cfg.Endpoint, opts())
	if err != nil {
		return nil, fmt.Errorf("storage: client: %w", err)
	}
	signer, err := minio.New(cfg.PublicEndpoint, opts())
	if err != nil {
		return nil, fmt.Errorf("storage: signer: %w", err)
	}
	s := &Store{cfg: cfg, client: client, signer: signer}
	if err := s.ensureBuckets(ctx); err != nil {
		return nil, err
	}
	return s, nil
}

func trimScheme(s string) string {
	s = strings.TrimPrefix(s, "https://")
	s = strings.TrimPrefix(s, "http://")
	return strings.TrimRight(s, "/")
}

func (s *Store) ensureBuckets(ctx context.Context) error {
	for _, b := range []string{s.cfg.BucketRecordings, s.cfg.BucketTranscripts, s.cfg.BucketProtocols} {
		ok, err := s.client.BucketExists(ctx, b)
		if err != nil {
			return fmt.Errorf("storage: check bucket %s: %w", b, err)
		}
		if !ok {
			if err := s.client.MakeBucket(ctx, b, minio.MakeBucketOptions{Region: region}); err != nil {
				return fmt.Errorf("storage: create bucket %s: %w", b, err)
			}
		}
		if err := s.client.SetBucketPolicy(ctx, b, ""); err != nil {
			return fmt.Errorf("storage: make bucket %s private: %w", b, err)
		}
	}
	return nil
}

func (s *Store) RecordingsBucket() string  { return s.cfg.BucketRecordings }
func (s *Store) TranscriptsBucket() string { return s.cfg.BucketTranscripts }
func (s *Store) ProtocolsBucket() string   { return s.cfg.BucketProtocols }

func (s *Store) OpenRecording(ctx context.Context, key string) (io.ReadCloser, error) {
	obj, err := s.client.GetObject(ctx, s.cfg.BucketRecordings, key, minio.GetObjectOptions{})
	if err != nil {
		return nil, err
	}
	if _, err := obj.Stat(); err != nil {
		obj.Close()
		return nil, err
	}
	return obj, nil
}

func (s *Store) PutTranscript(ctx context.Context, key, text string) error {
	return s.putText(ctx, s.cfg.BucketTranscripts, key, "text/plain; charset=utf-8", text)
}

func (s *Store) PutProtocol(ctx context.Context, key, text string) error {
	return s.putText(ctx, s.cfg.BucketProtocols, key, "text/markdown; charset=utf-8", text)
}

func (s *Store) putText(ctx context.Context, bucket, key, contentType, text string) error {
	_, err := s.client.PutObject(ctx, bucket, key, bytes.NewReader([]byte(text)), int64(len(text)),
		minio.PutObjectOptions{ContentType: contentType})
	return err
}

func (s *Store) GetTranscript(ctx context.Context, key string) (string, error) {
	return s.getText(ctx, s.cfg.BucketTranscripts, key)
}

func (s *Store) GetProtocol(ctx context.Context, key string) (string, error) {
	return s.getText(ctx, s.cfg.BucketProtocols, key)
}

func (s *Store) getText(ctx context.Context, bucket, key string) (string, error) {
	obj, err := s.client.GetObject(ctx, bucket, key, minio.GetObjectOptions{})
	if err != nil {
		return "", err
	}
	defer obj.Close()
	b, err := io.ReadAll(io.LimitReader(obj, maxTextSize))
	if err != nil {
		return "", err
	}
	return string(b), nil
}

func (s *Store) RecordingURL(ctx context.Context, key string, ttl time.Duration) (string, error) {
	return s.presign(ctx, s.cfg.BucketRecordings, key, ttl, "")
}

func (s *Store) TranscriptURL(ctx context.Context, key string, ttl time.Duration) (string, error) {
	return s.presign(ctx, s.cfg.BucketTranscripts, key, ttl, "attachment")
}

func (s *Store) ProtocolURL(ctx context.Context, key string, ttl time.Duration) (string, error) {
	return s.presign(ctx, s.cfg.BucketProtocols, key, ttl, "attachment")
}

func (s *Store) presign(ctx context.Context, bucket, key string, ttl time.Duration, disposition string) (string, error) {
	q := make(map[string][]string)
	if disposition != "" {
		name := key
		if i := strings.LastIndex(name, "/"); i >= 0 {
			name = name[i+1:]
		}
		q["response-content-disposition"] = []string{fmt.Sprintf(`%s; filename="%s"`, disposition, name)}
	}
	u, err := s.signer.PresignedGetObject(ctx, bucket, key, ttl, q)
	if err != nil {
		return "", err
	}
	return u.String(), nil
}
