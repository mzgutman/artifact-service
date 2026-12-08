package artifacts

import (
	"encoding/base64"
	"testing"

	pipelinev1 "github.com/tektoncd/pipeline/pkg/apis/pipeline/v1"
)

func TestContentFromInline_Valid(t *testing.T) {
	original := []byte("hello world")
	encoded := base64.StdEncoding.EncodeToString(original)

	data, err := contentFromInline(encoded)
	if err != nil {
		t.Fatalf("contentFromInline() error = %v", err)
	}
	if string(data) != "hello world" {
		t.Errorf("got %q, want %q", data, "hello world")
	}
}

func TestContentFromInline_InvalidBase64(t *testing.T) {
	_, err := contentFromInline("not!valid!base64!!!")
	if err == nil {
		t.Error("expected error for invalid base64")
	}
}

func TestFetchRawContent_Inline(t *testing.T) {
	original := []byte("test data")
	encoded := base64.StdEncoding.EncodeToString(original)

	val := pipelinev1.ArtifactValue{
		Inline: encoded,
	}
	data, err := FetchRawContent(val, nil)
	if err != nil {
		t.Fatalf("FetchRawContent() error = %v", err)
	}
	if string(data) != "test data" {
		t.Errorf("got %q, want %q", data, "test data")
	}
}

func TestFetchRawContent_ReferenceOnly(t *testing.T) {
	val := pipelinev1.ArtifactValue{}
	data, err := FetchRawContent(val, nil)
	if err != nil {
		t.Fatalf("FetchRawContent() error = %v", err)
	}
	if data != nil {
		t.Errorf("expected nil for reference-only value, got %d bytes", len(data))
	}
}

func TestFetchRawContent_NonOCIBackend(t *testing.T) {
	val := pipelinev1.ArtifactValue{
		Ref: &pipelinev1.ArtifactStorageRef{
			Backend:  "gcs",
			Location: "gs://bucket/path",
		},
	}
	data, err := FetchRawContent(val, nil)
	if err != nil {
		t.Fatalf("FetchRawContent() error = %v", err)
	}
	if data != nil {
		t.Errorf("expected nil for non-OCI backend, got %d bytes", len(data))
	}
}

func TestFetchRawContent_InlineTakesPrecedence(t *testing.T) {
	original := []byte("inline wins")
	encoded := base64.StdEncoding.EncodeToString(original)

	val := pipelinev1.ArtifactValue{
		Inline: encoded,
		Ref: &pipelinev1.ArtifactStorageRef{
			Backend:  "oci",
			Location: "quay.io/repo",
			Digest:   "sha256:abc",
		},
	}
	data, err := FetchRawContent(val, nil)
	if err != nil {
		t.Fatalf("FetchRawContent() error = %v", err)
	}
	if string(data) != "inline wins" {
		t.Errorf("got %q, want %q", data, "inline wins")
	}
}
