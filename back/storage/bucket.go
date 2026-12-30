package storage

import (
	"context"
	"io"
	"net/http"
	"net/url"
	"time"

	"github.com/minio/minio-go/v7"
	"github.com/minio/minio-go/v7/pkg/credentials"

	"aphel/fault"
)

const partSize = 8 << 20

type bucket struct {
	client *minio.Client
	name   string
}

func newBucket(settings Settings, secret *string) (Storage, error) {
	endpoint := "https://s3." + settings.Region + ".amazonaws.com"
	if settings.Endpoint != nil {
		endpoint = *settings.Endpoint
	}
	address, err := url.Parse(endpoint)
	if err != nil || address.Host == "" {
		return nil, fault.New(fault.Configuration, "", "invalid S3 storage configuration: the endpoint is not a URL")
	}
	style := minio.BucketLookupDNS
	if settings.ForcePathStyle {
		style = minio.BucketLookupPath
	}
	client, err := minio.New(address.Host, &minio.Options{
		Creds:        identity(settings.AccessKeyID, secret),
		Secure:       address.Scheme == "https",
		Region:       settings.Region,
		BucketLookup: style,
	})
	if err != nil {
		return nil, fault.Newf(fault.Configuration, "", "invalid S3 storage configuration: %v", err)
	}
	return bucket{client, settings.Bucket}, nil
}

func identity(keyID, secret *string) *credentials.Credentials {
	if keyID != nil && secret != nil {
		return credentials.NewStaticV4(*keyID, *secret, "")
	}
	return credentials.NewIAM("")
}

func (b bucket) Put(ctx context.Context, key string, content io.Reader, size int64) error {
	if err := checkKey(key); err != nil {
		return err
	}
	_, err := b.client.PutObject(ctx, b.name, key, content, size, minio.PutObjectOptions{PartSize: partSize})
	if err != nil {
		return kept(err)
	}
	return nil
}

func (b bucket) Open(ctx context.Context, key string) (io.ReadCloser, error) {
	if err := checkKey(key); err != nil {
		return nil, err
	}
	content, _, _, err := (&minio.Core{Client: b.client}).GetObject(ctx, b.name, key, minio.GetObjectOptions{})
	if absent(err) {
		return nil, missing()
	}
	if err != nil {
		return nil, failed(err)
	}
	return content, nil
}

func absent(err error) bool {
	return err != nil && minio.ToErrorResponse(err).StatusCode == http.StatusNotFound
}

func (b bucket) Delete(ctx context.Context, key string) error {
	if err := checkKey(key); err != nil {
		return err
	}
	if err := b.client.RemoveObject(ctx, b.name, key, minio.RemoveObjectOptions{}); err != nil && !absent(err) {
		return failed(err)
	}
	return nil
}

func (b bucket) DeletePrefix(ctx context.Context, prefix string) (int, error) {
	if err := checkKey(prefix); err != nil {
		return 0, err
	}
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	var listing error
	count := 0
	objects := make(chan minio.ObjectInfo)
	go func() {
		defer close(objects)
		for object := range b.client.ListObjects(ctx, b.name, minio.ListObjectsOptions{Prefix: prefix + "/", Recursive: true}) {
			if object.Err != nil {
				listing = object.Err
				return
			}
			count++
			select {
			case objects <- object:
			case <-ctx.Done():
				return
			}
		}
	}()
	var removal error
	for failure := range b.client.RemoveObjects(ctx, b.name, objects, minio.RemoveObjectsOptions{}) {
		if removal == nil && !absent(failure.Err) {
			removal = failure.Err
		}
	}
	if listing != nil {
		return 0, failed(listing)
	}
	if removal != nil {
		return 0, failed(removal)
	}
	return count, nil
}

func (b bucket) SignedURL(ctx context.Context, key string, lifetime time.Duration) (string, error) {
	if err := checkKey(key); err != nil {
		return "", err
	}
	address, err := b.client.PresignedGetObject(ctx, b.name, key, lifetime, nil)
	if err != nil {
		return "", failed(err)
	}
	return address.String(), nil
}
