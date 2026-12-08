package artifacts

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"testing"
)

func makeTarGz(t *testing.T, files map[string][]byte) []byte {
	t.Helper()
	var buf bytes.Buffer
	gw := gzip.NewWriter(&buf)
	tw := tar.NewWriter(gw)
	for name, content := range files {
		if err := tw.WriteHeader(&tar.Header{
			Name: name,
			Mode: 0644,
			Size: int64(len(content)),
		}); err != nil {
			t.Fatal(err)
		}
		if _, err := tw.Write(content); err != nil {
			t.Fatal(err)
		}
	}
	if err := tw.Close(); err != nil {
		t.Fatal(err)
	}
	if err := gw.Close(); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func TestExtractTarGz_SingleFile(t *testing.T) {
	input := map[string][]byte{"hello.txt": []byte("world")}
	data := makeTarGz(t, input)

	files, err := ExtractTarGz(data)
	if err != nil {
		t.Fatalf("ExtractTarGz() error = %v", err)
	}
	if len(files) != 1 {
		t.Fatalf("expected 1 file, got %d", len(files))
	}
	if string(files["hello.txt"]) != "world" {
		t.Errorf("content = %q, want %q", files["hello.txt"], "world")
	}
}

func TestExtractTarGz_MultipleFiles(t *testing.T) {
	input := map[string][]byte{
		"a.txt": []byte("alpha"),
		"b.txt": []byte("beta"),
	}
	data := makeTarGz(t, input)

	files, err := ExtractTarGz(data)
	if err != nil {
		t.Fatalf("ExtractTarGz() error = %v", err)
	}
	if len(files) != 2 {
		t.Fatalf("expected 2 files, got %d", len(files))
	}
	if string(files["a.txt"]) != "alpha" {
		t.Errorf("a.txt = %q, want %q", files["a.txt"], "alpha")
	}
	if string(files["b.txt"]) != "beta" {
		t.Errorf("b.txt = %q, want %q", files["b.txt"], "beta")
	}
}

func TestExtractTarGz_StripsDirectory(t *testing.T) {
	input := map[string][]byte{"subdir/file.txt": []byte("nested")}
	data := makeTarGz(t, input)

	files, err := ExtractTarGz(data)
	if err != nil {
		t.Fatalf("ExtractTarGz() error = %v", err)
	}
	if _, ok := files["file.txt"]; !ok {
		t.Error("expected path.Base stripping: 'file.txt' key not found")
	}
}

func TestExtractTarGz_EmptyArchive(t *testing.T) {
	data := makeTarGz(t, map[string][]byte{})
	files, err := ExtractTarGz(data)
	if err != nil {
		t.Fatalf("ExtractTarGz() error = %v", err)
	}
	if len(files) != 0 {
		t.Errorf("expected 0 files, got %d", len(files))
	}
}

func TestExtractTarGz_InvalidData(t *testing.T) {
	_, err := ExtractTarGz([]byte("not a tar.gz"))
	if err == nil {
		t.Error("expected error for invalid data")
	}
}

func TestRepackTar_SingleFile(t *testing.T) {
	input := map[string][]byte{"test.xml": []byte("<test/>")}
	data, err := RepackTar(input)
	if err != nil {
		t.Fatalf("RepackTar() error = %v", err)
	}

	tr := tar.NewReader(bytes.NewReader(data))
	hdr, err := tr.Next()
	if err != nil {
		t.Fatal(err)
	}
	if hdr.Name != "test.xml" {
		t.Errorf("name = %q, want %q", hdr.Name, "test.xml")
	}
	if hdr.Size != 7 {
		t.Errorf("size = %d, want 7", hdr.Size)
	}
}

func TestRepackTar_RoundTrip(t *testing.T) {
	input := map[string][]byte{
		"a.txt": []byte("alpha"),
		"b.txt": []byte("beta"),
	}
	data, err := RepackTar(input)
	if err != nil {
		t.Fatalf("RepackTar() error = %v", err)
	}

	tr := tar.NewReader(bytes.NewReader(data))
	got := make(map[string]bool)
	for {
		hdr, err := tr.Next()
		if err != nil {
			break
		}
		got[hdr.Name] = true
	}
	for name := range input {
		if !got[name] {
			t.Errorf("missing file %q in repacked tar", name)
		}
	}
}
