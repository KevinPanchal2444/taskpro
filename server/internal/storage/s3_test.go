package storage

import (
	"context"
	"errors"
	"io"
	"net/url"
	"os"
	"os/exec"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/minio/minio-go/v7"
)

// SeaweedFS 4.59, fixed by its hash.
const seaweed = "chrislusf/seaweedfs@sha256:99e4fa17c0e5e449e75faa67957a6216b4c342f9c5ab868474c25d5f028c3aef"

func docker(t *testing.T, args ...string) string {
	t.Helper()
	out, err := exec.Command("docker", args...).CombinedOutput()
	if err != nil {
		t.Fatalf("docker %s: %v: %s", args[0], err, out)
	}
	return strings.TrimSpace(string(out))
}

func TestBucket(t *testing.T) {
	if testing.Short() {
		t.Skip("needs Docker")
	}
	container := docker(t, "run", "-d", "-p", "127.0.0.1::8333", "-e", "AWS_ACCESS_KEY_ID=test", "-e", "AWS_SECRET_ACCESS_KEY=test-secret", seaweed, "server", "-s3")
	container = container[strings.LastIndexByte(container, '\n')+1:] // above it stands how the image was loaded
	t.Cleanup(func() {
		if out, err := exec.Command("docker", "rm", "-f", "-v", container).CombinedOutput(); err != nil {
			t.Errorf("%v: %s", err, out)
		}
	})
	at := S3{Endpoint: &url.URL{Scheme: "http", Host: strings.Fields(docker(t, "port", container, "8333/tcp"))[0]}, Bucket: "taskpro", Region: "us-east-1", AccessKey: "test", SecretKey: "test-secret"}
	s, err := NewBucket(at, t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(t.Context(), 90*time.Second)
	defer cancel()
	for err = errors.New("not asked"); err != nil; time.Sleep(200 * time.Millisecond) {
		if err = s.client.MakeBucket(ctx, at.Bucket, minio.MakeBucketOptions{}); ctx.Err() != nil {
			t.Fatalf("%v\n%s", err, docker(t, "logs", "--tail", "20", container))
		}
	}
	try(t, s)

	// Foreign things in the bucket are left alone.
	if _, err := s.client.Client.PutObject(ctx, at.Bucket, "somebody/else.txt", strings.NewReader("x"), 1, minio.PutObjectOptions{}); err != nil {
		t.Fatal(err)
	}
	if err := s.List(ctx, func(i Info) error { t.Errorf("listed: %+v", i); return nil }); err != nil {
		t.Error(err)
	}

	// A large file does not go through the memory.
	u, err := s.Begin()
	if err != nil {
		t.Fatal(err)
	}
	if err := u.Truncate(50e6); err != nil {
		t.Fatal(err)
	}
	var before, after runtime.MemStats
	runtime.ReadMemStats(&before)
	if err := s.Put(ctx, u, object); err != nil {
		t.Fatal(err)
	}
	runtime.ReadMemStats(&after)
	if grown := after.TotalAlloc - before.TotalAlloc; grown > 10e6 {
		t.Errorf("%d bytes of memory for 50 MB", grown)
	}
	if about, err := s.Head(ctx, object); err != nil || about.Bytes != 50e6 {
		t.Errorf("%+v %v", about, err)
	}
	in, err := s.GetRange(ctx, object, 49_999_990, 10)
	if err != nil {
		t.Fatal(err)
	}
	if text, err := io.ReadAll(in); err != nil || len(text) != 10 {
		t.Errorf("the last bytes: %q %v", text, err)
	}
	_ = in.Close()

	for _, want := range []bool{false, true} {
		if keeps, err := s.Try(ctx); err != nil || keeps != want {
			t.Errorf("keeps what is deleted: %t %v", keeps, err)
		}
		if err := s.client.EnableVersioning(ctx, at.Bucket); err != nil {
			t.Fatal(err)
		}
	}

	// A fault of the storage must not look like a file that is gone: the cleaning and the pages would believe it.
	for name, change := range map[string]func(*S3){
		"another bucket": func(s *S3) { s.Bucket = "nobody" },
		"a wrong key":    func(s *S3) { s.SecretKey = "wrong" },
		"no server":      func(s *S3) { s.Endpoint = &url.URL{Scheme: "http", Host: "127.0.0.1:1"} },
	} {
		wrong := at
		change(&wrong)
		b, err := NewBucket(wrong, os.TempDir())
		if err != nil {
			t.Fatal(err)
		}
		_, get := b.Get(ctx, object)
		_, head := b.Head(ctx, object)
		for what, err := range map[string]error{"get": get, "head": head, "list": b.List(ctx, func(Info) error { return nil })} {
			if err == nil || errors.Is(err, ErrMissing) || strings.Contains(err.Error(), wrong.SecretKey) {
				t.Errorf("%s, %s: %v", name, what, err)
			}
		}
	}
}
