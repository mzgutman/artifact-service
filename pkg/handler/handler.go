// Package handler implements the HTTP API for listing and downloading
// Tekton PipelineRun artifacts. It registers routes on a standard
// http.ServeMux and provides a CORS middleware for browser-based UI access.
package handler

import (
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"strings"

	"github.com/google/go-containerregistry/pkg/authn"
	"k8s.io/client-go/rest"

	"github.com/openshift-pipelines/artifact-service/pkg/artifacts"
	"github.com/openshift-pipelines/artifact-service/pkg/tekton"
)

// Register adds all API routes to the given mux.
func Register(mux *http.ServeMux, client *rest.RESTClient, keychain authn.Keychain) {
	mux.HandleFunc("/api/v1/pipelinerun/", listArtifacts(client, keychain))
	mux.HandleFunc("/api/v1/download/", downloadArtifact(client, keychain))
	mux.HandleFunc("/api/v1/details/", artifactDetails(client, keychain))
	mux.HandleFunc("/healthz", healthz)
	mux.HandleFunc("/readyz", healthz)
}

func listArtifacts(client *rest.RESTClient, keychain authn.Keychain) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		p := strings.TrimPrefix(r.URL.Path, "/api/v1/pipelinerun/")
		parts := strings.Split(strings.TrimSuffix(p, "/"), "/")

		if len(parts) < 2 {
			http.Error(w, `{"error":"path must be /api/v1/pipelinerun/{namespace}/{name}/artifacts"}`, http.StatusBadRequest)
			return
		}

		namespace, name := parts[0], parts[1]

		pr, err := tekton.GetPipelineRun(client, namespace, name)
		if err != nil {
			http.Error(w, fmt.Sprintf(`{"error":"failed to get PipelineRun: %v"}`, err), http.StatusInternalServerError)
			return
		}

		entries, err := artifacts.ExtractFromPipelineRun(client, pr, keychain)
		if err != nil {
			http.Error(w, fmt.Sprintf(`{"error":"failed to extract artifacts: %v"}`, err), http.StatusInternalServerError)
			return
		}

		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(map[string]interface{}{
			"pipelineRun": pr.Name,
			"namespace":   pr.Namespace,
			"artifacts":   entries,
		})
	}
}

func downloadArtifact(client *rest.RESTClient, keychain authn.Keychain) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		p := strings.TrimPrefix(r.URL.Path, "/api/v1/download/")
		parts := strings.Split(strings.TrimSuffix(p, "/"), "/")

		if len(parts) < 4 {
			http.Error(w, `{"error":"path must be /api/v1/download/{namespace}/{pipelinerun}/{task}/{artifactName}"}`, http.StatusBadRequest)
			return
		}

		namespace, prName, taskName, artifactName := parts[0], parts[1], parts[2], parts[3]

		pr, err := tekton.GetPipelineRun(client, namespace, prName)
		if err != nil {
			http.Error(w, fmt.Sprintf(`{"error":"failed to get PipelineRun: %v"}`, err), http.StatusInternalServerError)
			return
		}

		val, err := tekton.FindArtifactValue(client, pr, taskName, artifactName)
		if err != nil {
			http.Error(w, fmt.Sprintf(`{"error":"%v"}`, err), http.StatusNotFound)
			return
		}

		raw, err := artifacts.FetchRawContent(*val, keychain)
		if err != nil {
			http.Error(w, fmt.Sprintf(`{"error":"failed to fetch content: %v"}`, err), http.StatusInternalServerError)
			return
		}
		if raw == nil {
			http.Error(w, `{"error":"artifact has no downloadable content (subject/reference only)"}`, http.StatusBadRequest)
			return
		}

		files, err := artifacts.ExtractTarGz(raw)
		if err != nil {
			http.Error(w, fmt.Sprintf(`{"error":"failed to extract archive: %v"}`, err), http.StatusInternalServerError)
			return
		}

		if len(files) == 1 {
			for name, content := range files {
				w.Header().Set("Content-Type", "application/octet-stream")
				w.Header().Set("Content-Disposition", fmt.Sprintf(`attachment; filename="%s"`, name))
				w.Header().Set("Content-Length", fmt.Sprintf("%d", len(content)))
				w.Write(content)
				return
			}
		}

		tarData, err := artifacts.RepackTar(files)
		if err != nil {
			http.Error(w, fmt.Sprintf(`{"error":"failed to create tar: %v"}`, err), http.StatusInternalServerError)
			return
		}
		w.Header().Set("Content-Type", "application/x-tar")
		w.Header().Set("Content-Disposition", fmt.Sprintf(`attachment; filename="%s.tar"`, artifactName))
		w.Header().Set("Content-Length", fmt.Sprintf("%d", len(tarData)))
		w.Write(tarData)
	}
}

// artifactDetails returns the OCI manifest details (annotations and the
// subject the artifact is attached to) of one artifact, resolved the same
// way as download: /api/v1/details/{namespace}/{pipelinerun}/{task}/{artifactName}.
// Artifacts without a registry manifest (inline, reference-only) return an
// empty response, not an error.
func artifactDetails(client *rest.RESTClient, keychain authn.Keychain) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		p := strings.TrimPrefix(r.URL.Path, "/api/v1/details/")
		parts := strings.Split(strings.TrimSuffix(p, "/"), "/")

		if len(parts) < 4 {
			http.Error(w, `{"error":"path must be /api/v1/details/{namespace}/{pipelinerun}/{task}/{artifactName}"}`, http.StatusBadRequest)
			return
		}

		namespace, prName, taskName, artifactName := parts[0], parts[1], parts[2], parts[3]

		pr, err := tekton.GetPipelineRun(client, namespace, prName)
		if err != nil {
			http.Error(w, fmt.Sprintf(`{"error":"failed to get PipelineRun: %v"}`, err), http.StatusInternalServerError)
			return
		}

		val, err := tekton.FindArtifactValue(client, pr, taskName, artifactName)
		if err != nil {
			http.Error(w, fmt.Sprintf(`{"error":"%v"}`, err), http.StatusNotFound)
			return
		}

		details, err := artifacts.FetchManifestDetails(*val, keychain)
		if err != nil {
			http.Error(w, fmt.Sprintf(`{"error":"failed to fetch manifest details: %v"}`, err), http.StatusInternalServerError)
			return
		}
		if details == nil {
			// inline or reference-only: no registry manifest to describe
			details = &artifacts.ManifestDetails{}
		}

		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(details)
	}
}

func healthz(w http.ResponseWriter, _ *http.Request) {
	w.WriteHeader(http.StatusOK)
	fmt.Fprintln(w, "ok")
}

// CORSMiddleware wraps a handler with CORS headers.
func CORSMiddleware(next http.Handler) http.Handler {
	allowedOrigin := os.Getenv("ALLOWED_ORIGIN")
	if allowedOrigin == "" {
		allowedOrigin = "*"
	}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Access-Control-Allow-Origin", allowedOrigin)
		w.Header().Set("Access-Control-Allow-Methods", "GET, OPTIONS")
		w.Header().Set("Access-Control-Allow-Headers", "Content-Type, Authorization")
		if r.Method == http.MethodOptions {
			w.WriteHeader(http.StatusNoContent)
			return
		}
		next.ServeHTTP(w, r)
	})
}
