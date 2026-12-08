// Package artifacts handles fetching, extracting, and repacking Tekton
// artifact content from inline (base64-encoded tar.gz) and OCI registry
// blob storage backends.
package artifacts

import (
	"encoding/base64"
	"fmt"
	"io"
	"strings"

	"github.com/google/go-containerregistry/pkg/authn"
	crname "github.com/google/go-containerregistry/pkg/name"
	"github.com/google/go-containerregistry/pkg/v1/remote"
	pipelinev1 "github.com/tektoncd/pipeline/pkg/apis/pipeline/v1"
)

// FetchRawContent returns the raw tar.gz bytes for an artifact value.
// For inline artifacts it base64-decodes the embedded data.
// For OCI artifacts it fetches the blob from the registry using the
// provided keychain for authentication.
// Returns (nil, nil) for reference-only artifacts that have no fetchable content.
func FetchRawContent(val pipelinev1.ArtifactValue, keychain authn.Keychain) ([]byte, error) {
	if val.Inline != "" {
		return contentFromInline(val.Inline)
	}
	if val.Ref != nil && strings.EqualFold(val.Ref.Backend, "oci") {
		return contentFromOCI(val.Ref.Location, val.Ref.Digest, keychain)
	}
	return nil, nil
}

func contentFromInline(data string) ([]byte, error) {
	decoded, err := base64.StdEncoding.DecodeString(data)
	if err != nil {
		return nil, fmt.Errorf("base64 decode: %w", err)
	}
	return decoded, nil
}

func contentFromOCI(location, digest string, keychain authn.Keychain) ([]byte, error) {
	repoStr := location
	if idx := strings.Index(location, "@"); idx != -1 {
		repoStr = location[:idx]
	}

	ref, err := crname.NewDigest(repoStr + "@" + digest)
	if err != nil {
		return nil, fmt.Errorf("parse digest ref: %w", err)
	}

	if keychain == nil {
		keychain = authn.DefaultKeychain
	}

	layer, err := remote.Layer(ref, remote.WithAuthFromKeychain(keychain))
	if err != nil {
		return nil, fmt.Errorf("fetch layer: %w", err)
	}

	rc, err := layer.Compressed()
	if err != nil {
		return nil, fmt.Errorf("read layer: %w", err)
	}
	defer rc.Close()

	return io.ReadAll(rc)
}
