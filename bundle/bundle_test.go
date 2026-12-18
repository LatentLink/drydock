package bundle

import (
	"os"
	"path/filepath"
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
