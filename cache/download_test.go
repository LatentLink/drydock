package cache

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"sync/atomic"
	"testing"

	"github.com/LatentLink/drydock/registry"
)

func TestDownloadObjectResumeAndVerify(t *testing.T) {
	store, err := New(t.TempDir(), 0)
	if err != nil {
		t.Fatalf("New() = %v", err)
	}
	content := []byte("streamed-content")
	digest := digestOf(content)
	partial, err := store.PartialPath(digest)
	if err != nil {
		t.Fatalf("PartialPath() = %v", err)
	}
	if err := os.MkdirAll(filepath.Dir(partial), 0o700); err != nil {
		t.Fatalf("MkdirAll() = %v", err)
	}
	if err := os.WriteFile(partial, content[:5], 0o600); err != nil {
		t.Fatalf("WriteFile(partial) = %v", err)
	}
	offsets := []int64{}
	err = store.DownloadObject(context.Background(), digest, int64(len(content)), func(offset int64) (io.ReadCloser, error) {
		offsets = append(offsets, offset)
		return io.NopCloser(bytes.NewReader(content[offset:])), nil
	})
	if err != nil {
		t.Fatalf("DownloadObject() = %v", err)
	}
	if len(offsets) != 1 || offsets[0] != 5 {
		t.Fatalf("resume offsets = %v, want [5]", offsets)
	}
	reader, err := store.ReadObject(digest)
	if err != nil {
		t.Fatalf("ReadObject() = %v", err)
	}
	got, _ := io.ReadAll(reader)
	_ = reader.Close()
	if string(got) != string(content) {
		t.Fatalf("content = %q", got)
	}
	size, err := store.ObjectSize(digest)
	if err != nil || size != int64(len(content)) {
		t.Fatalf("ObjectSize() = %d, %v", size, err)
	}
	// Existing object returns without calling opener.
	err = store.DownloadObject(context.Background(), digest, int64(len(content)), func(int64) (io.ReadCloser, error) {
		return nil, errors.New("must not open")
	})
	if err != nil {
		t.Fatalf("DownloadObject(existing) = %v", err)
	}
}

func TestDownloadObjectFailuresAndEntryFS(t *testing.T) {
	store, err := New(t.TempDir(), 0)
	if err != nil {
		t.Fatalf("New() = %v", err)
	}
	content := []byte("abc")
	digest := digestOf(content)
	if err := store.DownloadObject(context.Background(), digest, 99, func(int64) (io.ReadCloser, error) {
		return io.NopCloser(bytes.NewReader(content)), nil
	}); err == nil {
		t.Fatal("DownloadObject(size mismatch) succeeded")
	}
	if err := store.DownloadObject(context.Background(), digest, -1, func(int64) (io.ReadCloser, error) {
		return io.NopCloser(strings.NewReader("wrong")), nil
	}); err == nil {
		t.Fatal("DownloadObject(digest mismatch) succeeded")
	}
	if err := store.DownloadObject(context.Background(), digest, -1, func(int64) (io.ReadCloser, error) {
		return nil, errors.New("open failed")
	}); err == nil {
		t.Fatal("DownloadObject(opener error) succeeded")
	}
	if err := store.DownloadObject(context.Background(), digest, -1, nil); err == nil {
		t.Fatal("DownloadObject(nil opener) succeeded")
	}
	if err := store.PutObject(digest, content); err != nil {
		t.Fatalf("PutObject() = %v", err)
	}
	entry := Entry{SchemaVersion: SchemaVersion, Locator: registry.Locator{Scheme: "local", Reference: "fixture"}, ImmutableID: "id", Files: []registry.File{
		{Path: "a.txt", Size: 3, Digest: digest},
	}}
	fsys := store.EntryFS(entry)
	data, err := fsys.ReadFile("a.txt")
	if err != nil || string(data) != "abc" {
		t.Fatalf("ReadFile() = %q, %v", data, err)
	}
	info, err := fsys.Stat("a.txt")
	if err != nil || info.Size() != 3 || info.IsDir() {
		t.Fatalf("Stat() = %+v, %v", info, err)
	}
	file, err := fsys.Open("a.txt")
	if err != nil {
		t.Fatalf("Open() = %v", err)
	}
	_ = file.Close()
	if _, err := fsys.ReadFile("missing"); err == nil {
		t.Fatal("ReadFile(missing) succeeded")
	}
	if _, err := fsys.ReadFile("../a.txt"); err == nil {
		t.Fatal("ReadFile(traversal) succeeded")
	}
}

func TestConcurrentDownloadAndPutSameDigestSerialized(t *testing.T) {
	store, err := New(t.TempDir(), 0)
	if err != nil {
		t.Fatalf("New() = %v", err)
	}
	content := bytes.Repeat([]byte("0123456789abcdef"), 1<<14)
	digest := digestOf(content)
	var openCalls atomic.Int32
	var wait sync.WaitGroup
	errs := make(chan error, 16)
	for i := 0; i < 8; i++ {
		wait.Add(1)
		go func() {
			defer wait.Done()
			if downloadErr := store.DownloadObject(context.Background(), digest, int64(len(content)), func(offset int64) (io.ReadCloser, error) {
				openCalls.Add(1)
				return io.NopCloser(bytes.NewReader(content[offset:])), nil
			}); downloadErr != nil {
				errs <- downloadErr
			}
		}()
	}
	for i := 0; i < 8; i++ {
		wait.Add(1)
		go func() {
			defer wait.Done()
			if putErr := store.PutObjectFrom(context.Background(), digest, bytes.NewReader(content)); putErr != nil {
				errs <- putErr
			}
		}()
	}
	wait.Wait()
	close(errs)
	for err := range errs {
		t.Fatalf("concurrent cache operation = %v", err)
	}
	if openCalls.Load() > 1 {
		t.Fatalf("opener calls = %d, want at most 1 (single serialized download)", openCalls.Load())
	}
	reader, err := store.ReadObject(digest)
	if err != nil {
		t.Fatalf("ReadObject() = %v", err)
	}
	got, err := io.ReadAll(reader)
	_ = reader.Close()
	if err != nil || !bytes.Equal(got, content) {
		t.Fatalf("ReadObject() corrupt: len=%d err=%v", len(got), err)
	}
	objectsRoot := filepath.Join(store.Root, "objects")
	if err := filepath.WalkDir(objectsRoot, func(path string, entry os.DirEntry, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		if strings.HasPrefix(entry.Name(), ".tmp-") || strings.HasSuffix(entry.Name(), ".partial") {
			t.Fatalf("leftover temp/partial file %s", path)
		}
		return nil
	}); err != nil {
		t.Fatalf("WalkDir() = %v", err)
	}
}

func TestConcurrentDownloadsDifferentDigestsWithQuota(t *testing.T) {
	contentSize := 64 << 10
	store, err := New(t.TempDir(), int64(contentSize*4))
	if err != nil {
		t.Fatalf("New() = %v", err)
	}
	var wait sync.WaitGroup
	errCh := make(chan error, 4)
	for i := 0; i < 4; i++ {
		data := bytes.Repeat([]byte{byte('a' + i)}, contentSize)
		digest := digestOf(data)
		wait.Add(1)
		go func() {
			defer wait.Done()
			if downloadErr := store.DownloadObject(context.Background(), digest, int64(len(data)), func(offset int64) (io.ReadCloser, error) {
				return io.NopCloser(bytes.NewReader(data[offset:])), nil
			}); downloadErr != nil {
				errCh <- downloadErr
			}
		}()
	}
	wait.Wait()
	close(errCh)
	for downloadErr := range errCh {
		t.Fatalf("DownloadObject() = %v", downloadErr)
	}
}

func TestQuotaIncrementalResumeAndUnknownSize(t *testing.T) {
	store, err := New(t.TempDir(), 10)
	if err != nil {
		t.Fatalf("New() = %v", err)
	}
	if err := store.PutObjectFrom(context.Background(), digestOf([]byte("abcd")), strings.NewReader("abcd")); err != nil {
		t.Fatalf("PutObjectFrom(4) = %v", err)
	}
	if err := store.CheckQuota(6); err != nil {
		t.Fatalf("CheckQuota(6) = %v", err)
	}
	if err := store.CheckQuota(7); err == nil {
		t.Fatal("CheckQuota(7) succeeded over quota")
	}
	if err := store.PutObjectFrom(context.Background(), digestOf([]byte("1234567")), strings.NewReader("1234567")); err == nil {
		t.Fatal("PutObjectFrom(over quota) succeeded")
	}
	if err := store.PutObjectFrom(context.Background(), digestOf([]byte("123456")), strings.NewReader("123456")); err != nil {
		t.Fatalf("PutObjectFrom(6) = %v", err)
	}
	if err := store.CheckQuota(1); err == nil {
		t.Fatal("CheckQuota(1) succeeded at quota")
	}

	resumeStore, err := New(t.TempDir(), 10)
	if err != nil {
		t.Fatalf("New() = %v", err)
	}
	content := []byte("0123456789")
	digest := digestOf(content)
	partial, err := resumeStore.PartialPath(digest)
	if err != nil {
		t.Fatalf("PartialPath() = %v", err)
	}
	if err := os.MkdirAll(filepath.Dir(partial), 0o700); err != nil {
		t.Fatalf("MkdirAll() = %v", err)
	}
	if err := os.WriteFile(partial, content[:4], 0o600); err != nil {
		t.Fatalf("WriteFile(partial) = %v", err)
	}
	offsets := []int64{}
	if err := resumeStore.DownloadObject(context.Background(), digest, int64(len(content)), func(offset int64) (io.ReadCloser, error) {
		offsets = append(offsets, offset)
		return io.NopCloser(bytes.NewReader(content[offset:])), nil
	}); err != nil {
		t.Fatalf("DownloadObject(resume quota) = %v", err)
	}
	if len(offsets) != 1 || offsets[0] != 4 {
		t.Fatalf("offsets = %v, want [4]", offsets)
	}
	if err := resumeStore.CheckQuota(1); err == nil {
		t.Fatal("CheckQuota after resumed commit succeeded at quota")
	}

	badStore, err := New(t.TempDir(), 8)
	if err != nil {
		t.Fatalf("New() = %v", err)
	}
	badContent := []byte("12345")
	badDigest := digestOf(badContent)
	badPartial, _ := badStore.PartialPath(badDigest)
	if err := os.MkdirAll(filepath.Dir(badPartial), 0o700); err != nil {
		t.Fatalf("MkdirAll() = %v", err)
	}
	if err := os.WriteFile(badPartial, bytes.Repeat([]byte("x"), 9), 0o600); err != nil {
		t.Fatalf("WriteFile(bad partial) = %v", err)
	}
	if err := badStore.DownloadObject(context.Background(), badDigest, int64(len(badContent)), func(int64) (io.ReadCloser, error) {
		return io.NopCloser(bytes.NewReader(badContent)), nil
	}); err != nil {
		t.Fatalf("DownloadObject(reset oversized partial) = %v", err)
	}

	unknownStore, err := New(t.TempDir(), 8)
	if err != nil {
		t.Fatalf("New() = %v", err)
	}
	ten := []byte("abcdefghij")
	tenDigest := digestOf(ten)
	if err := unknownStore.DownloadObject(context.Background(), tenDigest, -1, func(offset int64) (io.ReadCloser, error) {
		return io.NopCloser(bytes.NewReader(ten[offset:])), nil
	}); err == nil {
		t.Fatal("DownloadObject(unknown size over quota) succeeded")
	}
	unknownStore.QuotaBytes = 32
	if err := unknownStore.DownloadObject(context.Background(), tenDigest, -1, func(offset int64) (io.ReadCloser, error) {
		return io.NopCloser(bytes.NewReader(ten[offset:])), nil
	}); err != nil {
		t.Fatalf("DownloadObject(resume unknown size) = %v", err)
	}
}

func TestDownloadExistingCorruptObjectFailsClosed(t *testing.T) {
	store, err := New(t.TempDir(), 0)
	if err != nil {
		t.Fatalf("New() = %v", err)
	}
	content := []byte("abc")
	digest := digestOf(content)
	path, err := store.ObjectPath(digest)
	if err != nil {
		t.Fatalf("ObjectPath() = %v", err)
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatalf("MkdirAll() = %v", err)
	}
	if err := os.WriteFile(path, []byte("wrong-size"), 0o600); err != nil {
		t.Fatalf("WriteFile(corrupt) = %v", err)
	}
	if err := store.DownloadObject(context.Background(), digest, int64(len(content)), func(int64) (io.ReadCloser, error) {
		return io.NopCloser(bytes.NewReader(content)), nil
	}); err == nil {
		t.Fatal("DownloadObject(existing wrong size) succeeded")
	}
	wrongDigest := digestOf([]byte("xyz"))
	wrongPath, _ := store.ObjectPath(wrongDigest)
	if err := os.MkdirAll(filepath.Dir(wrongPath), 0o700); err != nil {
		t.Fatalf("MkdirAll() = %v", err)
	}
	if err := os.WriteFile(wrongPath, []byte("404"), 0o600); err != nil {
		t.Fatalf("WriteFile(corrupt digest) = %v", err)
	}
	if err := store.DownloadObject(context.Background(), wrongDigest, 3, func(int64) (io.ReadCloser, error) {
		return nil, errors.New("must not open")
	}); err == nil {
		t.Fatal("DownloadObject(existing corrupt digest) succeeded")
	}
}

type patternStream struct {
	remaining int64
	offset    int64
}

func (s *patternStream) Read(p []byte) (int, error) {
	if s.remaining <= 0 {
		return 0, io.EOF
	}
	n := len(p)
	if int64(n) > s.remaining {
		n = int(s.remaining)
	}
	for i := 0; i < n; i++ {
		p[i] = byte((s.offset + int64(i)) % 251)
	}
	s.offset += int64(n)
	s.remaining -= int64(n)
	return n, nil
}

func streamDigest(size int64) string {
	hasher := sha256.New()
	_, _ = io.Copy(hasher, &patternStream{remaining: size})
	return "sha256:" + hex.EncodeToString(hasher.Sum(nil))
}

func TestPutObjectFromLargeStreamingBoundedMemory(t *testing.T) {
	store, err := New(t.TempDir(), 0)
	if err != nil {
		t.Fatalf("New() = %v", err)
	}
	const size = 16 << 20
	digest := streamDigest(size)
	runtime.GC()
	var before, after runtime.MemStats
	runtime.ReadMemStats(&before)
	if err := store.PutObjectFrom(context.Background(), digest, &patternStream{remaining: size}); err != nil {
		t.Fatalf("PutObjectFrom(large) = %v", err)
	}
	runtime.ReadMemStats(&after)
	if allocated := after.TotalAlloc - before.TotalAlloc; allocated > 8<<20 {
		t.Fatalf("PutObjectFrom allocated %d bytes for %d-byte stream (not bounded streaming)", allocated, size)
	}
	reader, err := store.ReadObject(digest)
	if err != nil {
		t.Fatalf("ReadObject() = %v", err)
	}
	hasher := sha256.New()
	copied, err := io.Copy(hasher, reader)
	_ = reader.Close()
	if err != nil || copied != size {
		t.Fatalf("ReadObject() copied=%d err=%v", copied, err)
	}
	if "sha256:"+hex.EncodeToString(hasher.Sum(nil)) != digest {
		t.Fatal("stored large object digest mismatch")
	}
}

func BenchmarkPutObjectFromStreaming(b *testing.B) {
	store, err := New(b.TempDir(), 0)
	if err != nil {
		b.Fatalf("New() = %v", err)
	}
	const size = 1 << 20
	digest := streamDigest(size)
	b.SetBytes(size)
	b.ResetTimer()
	for b.Loop() {
		path, _ := store.ObjectPath(digest)
		_ = os.Remove(path)
		if err := store.PutObjectFrom(context.Background(), digest, &patternStream{remaining: size}); err != nil {
			b.Fatalf("PutObjectFrom() = %v", err)
		}
	}
}

func BenchmarkCheckQuotaIncremental(b *testing.B) {
	store, err := New(b.TempDir(), 1<<30)
	if err != nil {
		b.Fatalf("New() = %v", err)
	}
	if err := store.CheckQuota(1); err != nil {
		b.Fatalf("CheckQuota() = %v", err)
	}
	b.ResetTimer()
	for b.Loop() {
		if err := store.CheckQuota(1); err != nil {
			b.Fatalf("CheckQuota() = %v", err)
		}
	}
}

func TestDownloadObjectEmptyContent(t *testing.T) {
	store, err := New(t.TempDir(), 0)
	if err != nil {
		t.Fatalf("New() = %v", err)
	}
	digest := digestOf(nil)
	if err := store.DownloadObject(context.Background(), digest, 0, func(offset int64) (io.ReadCloser, error) {
		if offset != 0 {
			t.Fatalf("offset = %d, want 0", offset)
		}
		return io.NopCloser(bytes.NewReader(nil)), nil
	}); err != nil {
		t.Fatalf("DownloadObject(empty) = %v", err)
	}
	size, err := store.ObjectSize(digest)
	if err != nil || size != 0 {
		t.Fatalf("ObjectSize(empty) = %d, %v", size, err)
	}
}
