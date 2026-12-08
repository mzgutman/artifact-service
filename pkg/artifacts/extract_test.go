package artifacts

import (
	"encoding/base64"
	"testing"

	pipelinev1 "github.com/tektoncd/pipeline/pkg/apis/pipeline/v1"
)

func TestLocationFromValue_Ref(t *testing.T) {
	val := pipelinev1.ArtifactValue{
		Ref: &pipelinev1.ArtifactStorageRef{
			Location: "quay.io/repo@sha256:abc",
		},
	}
	got := locationFromValue(val)
	if got != "quay.io/repo@sha256:abc" {
		t.Errorf("locationFromValue() = %q, want %q", got, "quay.io/repo@sha256:abc")
	}
}

func TestLocationFromValue_Inline(t *testing.T) {
	val := pipelinev1.ArtifactValue{
		Inline: "base64data",
	}
	got := locationFromValue(val)
	if got != "inline" {
		t.Errorf("locationFromValue() = %q, want %q", got, "inline")
	}
}

func TestLocationFromValue_Unknown(t *testing.T) {
	val := pipelinev1.ArtifactValue{}
	got := locationFromValue(val)
	if got != "unknown" {
		t.Errorf("locationFromValue() = %q, want %q", got, "unknown")
	}
}

func TestLocationFromValue_RefWithEmptyLocation(t *testing.T) {
	val := pipelinev1.ArtifactValue{
		Ref: &pipelinev1.ArtifactStorageRef{
			Location: "",
		},
		Inline: "data",
	}
	got := locationFromValue(val)
	if got != "inline" {
		t.Errorf("locationFromValue() = %q, want %q", got, "inline")
	}
}

func TestProcessValues_Subject(t *testing.T) {
	arts := []pipelinev1.Artifact{
		{
			Name:    "image",
			Subject: true,
			Values: []pipelinev1.ArtifactValue{
				{Uri: "quay.io/my/image@sha256:abc"},
			},
		},
	}
	entries := processValues(arts, "build", "2024-01-01T00:00:00Z", nil)
	if len(entries) != 1 {
		t.Fatalf("expected 1 entry, got %d", len(entries))
	}
	e := entries[0]
	if e.Name != "quay.io/my/image@sha256:abc" {
		t.Errorf("Name = %q", e.Name)
	}
	if e.Type != "image" {
		t.Errorf("Type = %q", e.Type)
	}
	if e.Task != "build" {
		t.Errorf("Task = %q", e.Task)
	}
	if e.Location != "quay.io/my/image@sha256:abc" {
		t.Errorf("Location = %q", e.Location)
	}
}

func TestProcessValues_InlineSingleFile(t *testing.T) {
	tarGz := makeTarGz(t, map[string][]byte{"result.xml": []byte("<test/>")})
	encoded := base64.StdEncoding.EncodeToString(tarGz)

	arts := []pipelinev1.Artifact{
		{
			Name: "test-results",
			Values: []pipelinev1.ArtifactValue{
				{Inline: encoded},
			},
		},
	}
	entries := processValues(arts, "test-task", "2024-01-01T00:00:00Z", nil)
	if len(entries) != 1 {
		t.Fatalf("expected 1 entry, got %d", len(entries))
	}
	if entries[0].Name != "result.xml" {
		t.Errorf("Name = %q, want %q", entries[0].Name, "result.xml")
	}
	if entries[0].Location != "inline" {
		t.Errorf("Location = %q, want %q", entries[0].Location, "inline")
	}
}

func TestProcessValues_InlineMultipleFiles(t *testing.T) {
	tarGz := makeTarGz(t, map[string][]byte{
		"a.txt": []byte("a"),
		"b.txt": []byte("b"),
	})
	encoded := base64.StdEncoding.EncodeToString(tarGz)

	arts := []pipelinev1.Artifact{
		{
			Name: "logs",
			Values: []pipelinev1.ArtifactValue{
				{Inline: encoded},
			},
		},
	}
	entries := processValues(arts, "task", "2024-01-01T00:00:00Z", nil)
	if len(entries) != 1 {
		t.Fatalf("expected 1 entry, got %d", len(entries))
	}
	if entries[0].Name != "logs.tar.gz" {
		t.Errorf("Name = %q, want %q", entries[0].Name, "logs.tar.gz")
	}
}

func TestProcessValues_NoValues(t *testing.T) {
	arts := []pipelinev1.Artifact{
		{
			Name:   "empty",
			Values: nil,
		},
	}
	entries := processValues(arts, "task", "", nil)
	if len(entries) != 0 {
		t.Errorf("expected 0 entries, got %d", len(entries))
	}
}

func TestProcessValues_UnfetchableContent(t *testing.T) {
	arts := []pipelinev1.Artifact{
		{
			Name: "unknown-backend",
			Values: []pipelinev1.ArtifactValue{
				{
					Ref: &pipelinev1.ArtifactStorageRef{
						Backend:  "s3",
						Location: "s3://bucket/key",
					},
				},
			},
		},
	}
	entries := processValues(arts, "task", "", nil)
	if len(entries) != 1 {
		t.Fatalf("expected 1 entry, got %d", len(entries))
	}
	if entries[0].Name != "unknown-backend.tar.gz" {
		t.Errorf("Name = %q, want %q", entries[0].Name, "unknown-backend.tar.gz")
	}
}

func TestProcessValues_Size(t *testing.T) {
	arts := []pipelinev1.Artifact{
		{
			Name:    "img",
			Subject: true,
			Values: []pipelinev1.ArtifactValue{
				{Uri: "quay.io/img@sha256:abc", Size: 12345},
			},
		},
	}
	entries := processValues(arts, "build", "", nil)
	if entries[0].Size != 12345 {
		t.Errorf("Size = %d, want 12345", entries[0].Size)
	}
}
