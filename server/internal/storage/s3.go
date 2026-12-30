package storage

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/url"
	"path"

	"github.com/minio/minio-go/v7"
	"github.com/minio/minio-go/v7/pkg/credentials"
)

// S3 says where a bucket is and with which key it opens.
type S3 struct {
	Endpoint                             *url.URL
	Bucket, Region, AccessKey, SecretKey string
}

// Bucket is an S3-compatible storage. Contents lie at the same places as in a Folder, so one can be copied to the other.
type Bucket struct {
	incoming // on the disk of the server, because the size of an upload is known only at its end
	client   minio.Core
	name     string
}

// NewBucket asks nothing of the storage yet, so a server also starts while it is away.
func NewBucket(where S3, incomingIn string) (*Bucket, error) {
	client, err := minio.NewCore(where.Endpoint.Host, &minio.Options{
		Creds: credentials.NewStaticV4(where.AccessKey, where.SecretKey, ""), Secure: where.Endpoint.Scheme == "https", Region: where.Region, MaxRetries: 3})
	if err != nil {
		return nil, err
	}
	return &Bucket{incoming(incomingIn), *client, where.Bucket}, nil
}

// missing turns the answer that there is no such object into ErrMissing. A bucket that is missing is another fault.
func missing(err error) error {
	if err != nil && minio.ToErrorResponse(err).Code == minio.NoSuchKey {
		return ErrMissing
	}
	return err
}

func (b *Bucket) Put(ctx context.Context, u *Upload, key string) error {
	defer u.Close()
	to, err := Place(key)
	if err != nil {
		return err
	}
	size, err := u.Seek(0, io.SeekEnd)
	if err != nil {
		return err
	}
	if _, err := u.Seek(0, io.SeekStart); err != nil {
		return err
	}
	_, err = b.client.Client.PutObject(ctx, b.name, to, u.File, size, minio.PutObjectOptions{ContentType: "application/octet-stream"})
	return err
}

func (b *Bucket) Get(ctx context.Context, key string) (io.ReadCloser, error) {
	return b.get(ctx, key, minio.GetObjectOptions{})
}

func (b *Bucket) GetRange(ctx context.Context, key string, from, length int64) (io.ReadCloser, error) {
	var options minio.GetObjectOptions
	if err := options.SetRange(from, from+length-1); err != nil {
		return nil, err
	}
	return b.get(ctx, key, options)
}

func (b *Bucket) get(ctx context.Context, key string, options minio.GetObjectOptions) (io.ReadCloser, error) {
	at, err := Place(key)
	if err != nil {
		return nil, err
	}
	content, _, _, err := b.client.GetObject(ctx, b.name, at, options)
	if err != nil {
		return nil, missing(err)
	}
	return content, nil
}

func (b *Bucket) Head(ctx context.Context, key string) (Info, error) {
	at, err := Place(key)
	if err != nil {
		return Info{}, err
	}
	about, err := b.client.StatObject(ctx, b.name, at, minio.StatObjectOptions{})
	if err = missing(err); errors.Is(err, ErrMissing) { // the answer has no text, and says the same without the bucket
		if there, fault := b.client.BucketExists(ctx, b.name); fault != nil || !there {
			return Info{}, errors.Join(fault, errors.New("the bucket is missing"))
		}
	}
	if err != nil {
		return Info{}, err
	}
	return Info{key, about.Size, about.LastModified}, nil
}

func (b *Bucket) List(ctx context.Context, each func(Info) error) error {
	for object := range b.client.ListObjectsIter(ctx, b.name, minio.ListObjectsOptions{Recursive: true}) {
		if object.Err != nil {
			return object.Err
		}
		key := path.Base(object.Key)
		if place, err := Place(key); err != nil || place != object.Key {
			continue // somebody else has put it there
		}
		if err := each(Info{key, object.Size, object.LastModified}); err != nil {
			return err
		}
	}
	return ctx.Err()
}

func (b *Bucket) Delete(ctx context.Context, key string) error {
	at, err := Place(key)
	if err != nil {
		return err
	}
	return missing(b.client.RemoveObject(ctx, b.name, at, minio.RemoveObjectOptions{}))
}

// Try writes, reads and deletes something small, and says whether the bucket keeps what is deleted or overwritten.
func (b *Bucket) Try(ctx context.Context) (keeps bool, err error) {
	const key = "taskpro-doctor"
	u, err := b.Begin()
	if err != nil {
		return false, err
	}
	defer u.Close()
	if _, err := io.WriteString(u, key); err != nil {
		return false, err
	}
	if err := b.Put(ctx, u, key); err != nil {
		return false, err
	}
	_, err = b.Head(ctx, key)
	if err := errors.Join(err, b.Delete(ctx, key)); err != nil {
		return false, err
	}
	versions, err := b.client.GetBucketVersioning(ctx, b.name)
	if response := minio.ToErrorResponse(err); err != nil && (response.StatusCode == http.StatusNotImplemented || response.StatusCode == http.StatusForbidden) {
		return false, nil // it cannot, or the key may not ask
	}
	return versions.Enabled(), err
}
