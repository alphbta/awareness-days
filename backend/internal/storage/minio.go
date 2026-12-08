package storage

import (
	"context"
	"fmt"
	"log"
	"os"

	"github.com/minio/minio-go/v7"
	"github.com/minio/minio-go/v7/pkg/credentials"
)

type StorageService struct {
	client         *minio.Client
	bucket         string
	publicEndpoint string
}

func NewStorageService() (*StorageService, error) {
	endpoint := os.Getenv("MINIO_ENDPOINT")
	accessKey := os.Getenv("MINIO_ROOT_USER")
	secretKey := os.Getenv("MINIO_ROOT_PASSWORD")
	bucket := os.Getenv("MINIO_BUCKET")
	publicEndpoint := os.Getenv("MINIO_PUBLIC_ENDPOINT")

	client, err := minio.New(endpoint, &minio.Options{
		Creds:  credentials.NewStaticV4(accessKey, secretKey, ""),
		Secure: false,
	})
	if err != nil {
		return nil, fmt.Errorf("failed to create minio client: %w", err)
	}

	ctx := context.Background()
	exists, err := client.BucketExists(ctx, bucket)
	if err != nil {
		return nil, fmt.Errorf("failed to check bucket: %w", err)
	}

	if !exists {
		err = client.MakeBucket(ctx, bucket, minio.MakeBucketOptions{})
		if err != nil {
			return nil, fmt.Errorf("failed to create bucket: %w", err)
		}
	}

	policy := fmt.Sprintf(`{
		"Version": "2012-10-17",
		"Statement": [
			{
				"Effect": "Allow",
				"Principal": {"AWS": ["*"]},
				"Action": ["s3:GetObject"],
				"Resource": ["arn:aws:s3:::%s/*"]
			}
		]
	}`, bucket)

	err = client.SetBucketPolicy(ctx, bucket, policy)
	if err != nil {
		log.Printf("Warning: failed to set bucket policy (may already be public): %v", err)
	}

	return &StorageService{
		client:         client,
		bucket:         bucket,
		publicEndpoint: publicEndpoint,
	}, nil
}

/*
func (s *StorageService) DeleteObject(objectName string) error {
	err := s.client.RemoveObject(context.Background(), s.bucket, objectName, minio.RemoveObjectOptions{})

	if err != nil {
		log.Printf("Warning: failed to delete object '%s': %v", objectName, err)
		return err
	}

	return nil
}*/
