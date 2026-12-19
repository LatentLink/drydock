package bundle

import (
	"archive/tar"
	"context"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/LatentLink/drydock/emit"
	"github.com/LatentLink/drydock/model_spec"
)

func fixtureSpec(t *testing.T) model_spec.Spec {
	t.Helper()
	dir := t.TempDir()
	artifact := filepath.Join(dir, "model.gguf")
	if err := os.WriteFile(artifact, []byte("gguf-data"), 0o600); err != nil {
		t.Fatalf("WriteFile() = %v", err)
	}
	spec, err := emit.Emit(emit.Request{
		Source: "local://mirror", ModelID: "m", Version: "1", Format: "gguf", Quantization: "q4_k_m",
		ArtifactPath: artifact, Platform: "linux-amd64",
	})
	if err != nil {
		t.Fatalf("emit.Emit() = %v", err)
	}
	return spec
}

func TestBundleCreateVerifyDeterministic(t *testing.T) {
	spec := fixtureSpec(t)
	dir := t.TempDir()
	firstPath := filepath.Join(dir, "first.bundle")
	secondPath := filepath.Join(dir, "second.bundle")
	firstDigest, err := Create(spec, firstPath)
	if err != nil {
		t.Fatalf("Create(first) = %v", err)
	}
	secondDigest, err := Create(spec, secondPath)
	if err != nil {
		t.Fatalf("Create(second) = %v", err)
	}
	if firstDigest != secondDigest || !strings.HasPrefix(firstDigest, "sha256:") {
		t.Fatalf("digests = %q vs %q", firstDigest, secondDigest)
	}
	verified, err := Verify(firstPath)
	if err != nil {
		t.Fatalf("Verify() = %v", err)
	}
	if verified.ModelID != spec.ModelID || verified.Hash != spec.Hash {
		t.Fatalf("verified = %+v", verified)
	}
}

func TestBundleRetentionAndRollbackSafety(t *testing.T) {
	spec := fixtureSpec(t)
	dir := t.TempDir()
	paths := make([]string, 3)
	for i := range paths {
		paths[i] = filepath.Join(dir, strings.Repeat("a", i+1)+".bundle")
		if _, err := Create(spec, paths[i]); err != nil {
			t.Fatalf("Create(%d) = %v", i, err)
		}
		// Deterministic ordering via distinct modtimes.
		when := time.Unix(1000+int64(i), 0).UTC()
		if err := os.Chtimes(paths[i], when, when); err != nil {
			t.Fatalf("Chtimes() = %v", err)
		}
	}
	result, err := Retain(dir, 2)
	if err != nil {
		t.Fatalf("Retain() = %v", err)
	}
	if len(result.Kept) != 2 || len(result.Removed) != 1 || result.Removed[0] != paths[0] {
		t.Fatalf("retention result = %+v", result)
	}
	if _, err := os.Stat(paths[0]); !os.IsNotExist(err) {
		t.Fatalf("expired bundle still exists: %v", err)
	}
	if _, err := Retain(dir, 0); err == nil {
		t.Fatal("Retain(keep=0) succeeded")
	}
	if _, err := Retain(filepath.Join(dir, "missing"), 1); err == nil {
		t.Fatal("Retain(missing dir) succeeded")
	}
	// Failed Create must not clobber an existing bundle at the target path.
	before, err := os.ReadFile(paths[2])
	if err != nil {
		t.Fatalf("ReadFile() = %v", err)
	}
	tampered := spec
	tampered.Artifacts = append([]model_spec.Artifact(nil), spec.Artifacts...)
	tampered.Artifacts[0].SizeBytes = 999
	if _, err := Create(tampered, paths[2]); err == nil {
		t.Fatal("Create(tampered existing path) succeeded")
	}
	after, err := os.ReadFile(paths[2])
	if err != nil || string(before) != string(after) {
		t.Fatalf("existing bundle changed on failed Create: %v", err)
	}
	if _, err := Verify(paths[2]); err != nil {
		t.Fatalf("Verify(existing after failed Create) = %v", err)
	}
}

func TestBundleFailClosed(t *testing.T) {
	spec := fixtureSpec(t)
	dir := t.TempDir()
	if _, err := Create(model_spec.Spec{}, filepath.Join(dir, "bad.bundle")); err == nil {
		t.Fatal("Create(invalid spec) succeeded")
	}
	if _, err := Create(spec, ""); err == nil {
		t.Fatal("Create(empty output) succeeded")
	}
	badID := spec
	badID.Artifacts = append([]model_spec.Artifact(nil), spec.Artifacts...)
	badID.Artifacts[0].ID = "../escape"
	if _, err := Create(badID, filepath.Join(dir, "badid.bundle")); err == nil {
		t.Fatal("Create(unsafe artifact id) succeeded")
	}
	tampered := spec
	tampered.Artifacts = append([]model_spec.Artifact(nil), spec.Artifacts...)
	tampered.Artifacts[0].SizeBytes = 999
	tampered.Hash = spec.Hash
	if _, err := Create(tampered, filepath.Join(dir, "tampered.bundle")); err == nil {
		t.Fatal("Create(tampered artifact) succeeded")
	}
	if _, err := Verify(filepath.Join(dir, "missing.bundle")); err == nil {
		t.Fatal("Verify(missing) succeeded")
	}
	notTar := filepath.Join(dir, "not.bundle")
	if err := os.WriteFile(notTar, []byte("not-tar"), 0o600); err != nil {
		t.Fatalf("WriteFile() = %v", err)
	}
	if _, err := Verify(notTar); err == nil {
		t.Fatal("Verify(not tar) succeeded")
	}
}

func TestBundleLargeStreamingBoundedMemory(t *testing.T) {
	dir := t.TempDir()
	artifactPath := filepath.Join(dir, "large.gguf")
	const size = 16 << 20
	file, err := os.Create(artifactPath)
	if err != nil {
		t.Fatalf("Create() = %v", err)
	}
	chunk := make([]byte, 64<<10)
	for i := range chunk {
		chunk[i] = byte(i)
	}
	for remaining := size; remaining > 0; {
		n := len(chunk)
		if remaining < n {
			n = remaining
		}
		if _, err := file.Write(chunk[:n]); err != nil {
			t.Fatalf("Write() = %v", err)
		}
		remaining -= n
	}
	if err := file.Close(); err != nil {
		t.Fatalf("Close() = %v", err)
	}
	spec, err := emit.Emit(emit.Request{
		Source: "local://mirror", ModelID: "large", Version: "1", Format: "gguf",
		ArtifactPath: artifactPath, Platform: "linux-amd64",
	})
	if err != nil {
		t.Fatalf("emit.Emit() = %v", err)
	}
	bundlePath := filepath.Join(dir, "large.bundle")
	runtime.GC()
	var before, after runtime.MemStats
	runtime.ReadMemStats(&before)
	if _, err := CreateContext(context.Background(), spec, bundlePath); err != nil {
		t.Fatalf("CreateContext(large) = %v", err)
	}
	runtime.ReadMemStats(&after)
	if allocated := after.TotalAlloc - before.TotalAlloc; allocated > 8<<20 {
		t.Fatalf("CreateContext allocated %d bytes for %d-byte artifact", allocated, size)
	}
	runtime.GC()
	runtime.ReadMemStats(&before)
	if _, err := VerifyContext(context.Background(), bundlePath); err != nil {
		t.Fatalf("VerifyContext(large) = %v", err)
	}
	runtime.ReadMemStats(&after)
	if allocated := after.TotalAlloc - before.TotalAlloc; allocated > 8<<20 {
		t.Fatalf("VerifyContext allocated %d bytes for %d-byte artifact", allocated, size)
	}
}

func TestBundleTarValidationCapsAndNegatives(t *testing.T) {
	spec := fixtureSpec(t)
	dir := t.TempDir()

	t.Run("oversized spec entry", func(t *testing.T) {
		path := filepath.Join(dir, "oversized-spec.bundle")
		file, err := os.Create(path)
		if err != nil {
			t.Fatalf("Create() = %v", err)
		}
		writer := tar.NewWriter(file)
		header := &tar.Header{Name: specEntry, Mode: 0o600, Size: maxSpecBytes + 1, ModTime: time.Unix(0, 0).UTC()}
		if err := writer.WriteHeader(header); err != nil {
			t.Fatalf("WriteHeader() = %v", err)
		}
		_, _ = io.CopyN(writer, zeroReader{}, maxSpecBytes+1)
		_ = writer.Close()
		_ = file.Close()
		if _, err := Verify(path); err == nil || !strings.Contains(err.Error(), "exceeds size limit") {
			t.Fatalf("Verify(oversized spec) = %v", err)
		}
	})

	t.Run("duplicate entry", func(t *testing.T) {
		path := filepath.Join(dir, "duplicate.bundle")
		file, err := os.Create(path)
		if err != nil {
			t.Fatalf("Create() = %v", err)
		}
		writer := tar.NewWriter(file)
		data, err := marshalSpec(spec)
		if err != nil {
			t.Fatalf("marshalSpec() = %v", err)
		}
		if err := writeEntry(writer, specEntry, data); err != nil {
			t.Fatalf("writeEntry() = %v", err)
		}
		if err := writeEntry(writer, specEntry, data); err != nil {
			t.Fatalf("writeEntry() = %v", err)
		}
		_ = writer.Close()
		_ = file.Close()
		if _, err := Verify(path); err == nil || !strings.Contains(err.Error(), "duplicate") {
			t.Fatalf("Verify(duplicate) = %v", err)
		}
	})

	t.Run("artifact size mismatch", func(t *testing.T) {
		path := filepath.Join(dir, "size-mismatch.bundle")
		file, err := os.Create(path)
		if err != nil {
			t.Fatalf("Create() = %v", err)
		}
		writer := tar.NewWriter(file)
		data, err := marshalSpec(spec)
		if err != nil {
			t.Fatalf("marshalSpec() = %v", err)
		}
		if err := writeEntry(writer, specEntry, data); err != nil {
			t.Fatalf("writeEntry() = %v", err)
		}
		artifactBytes := []byte("too-long-artifact")
		header := &tar.Header{Name: "artifacts/" + spec.Artifacts[0].ID, Mode: 0o600, Size: int64(len(artifactBytes)), ModTime: time.Unix(0, 0).UTC()}
		if err := writer.WriteHeader(header); err != nil {
			t.Fatalf("WriteHeader() = %v", err)
		}
		if _, err := writer.Write(artifactBytes); err != nil {
			t.Fatalf("Write() = %v", err)
		}
		_ = writer.Close()
		_ = file.Close()
		if _, err := Verify(path); err == nil || !strings.Contains(err.Error(), "size does not match") {
			t.Fatalf("Verify(size mismatch) = %v", err)
		}
	})

	t.Run("too many entries", func(t *testing.T) {
		path := filepath.Join(dir, "too-many.bundle")
		file, err := os.Create(path)
		if err != nil {
			t.Fatalf("Create() = %v", err)
		}
		writer := tar.NewWriter(file)
		header := &tar.Header{Name: "artifacts/x", Mode: 0o600, Size: 0, ModTime: time.Unix(0, 0).UTC()}
		for i := 0; i <= maxTarEntries; i++ {
			header.Name = "artifacts/a" + strconv.Itoa(i)
			if err := writer.WriteHeader(header); err != nil {
				t.Fatalf("WriteHeader(%d) = %v", i, err)
			}
		}
		_ = writer.Close()
		_ = file.Close()
		if _, err := Verify(path); err == nil || !strings.Contains(err.Error(), "too many entries") {
			t.Fatalf("Verify(too many) = %v", err)
		}
	})

	t.Run("canceled verify and create", func(t *testing.T) {
		validPath := filepath.Join(dir, "valid.bundle")
		if _, err := Create(spec, validPath); err != nil {
			t.Fatalf("Create() = %v", err)
		}
		ctx, cancel := context.WithCancel(context.Background())
		cancel()
		if _, err := VerifyContext(ctx, validPath); err == nil {
			t.Fatal("VerifyContext(canceled) succeeded")
		}
		output := filepath.Join(dir, "canceled.bundle")
		if _, err := CreateContext(ctx, spec, output); err == nil {
			t.Fatal("CreateContext(canceled) succeeded")
		}
		if _, err := os.Stat(output); !os.IsNotExist(err) {
			t.Fatalf("canceled CreateContext left output: %v", err)
		}
	})
}

type zeroReader struct{}

func (zeroReader) Read(p []byte) (int, error) {
	for i := range p {
		p[i] = 0
	}
	return len(p), nil
}
