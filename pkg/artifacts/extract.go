package artifacts

import (
	"log"

	"github.com/google/go-containerregistry/pkg/authn"
	pipelinev1 "github.com/tektoncd/pipeline/pkg/apis/pipeline/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/client-go/rest"

	"github.com/openshift-pipelines/artifact-service/pkg/tekton"
)

// ArtifactEntry represents a single artifact in the API response.
type ArtifactEntry struct {
	Name     string `json:"name"`
	Type     string `json:"type"`
	Location string `json:"location"`
	Size     int64  `json:"size"`
	Created  string `json:"created"`
	Task     string `json:"task"`
}

// ExtractFromPipelineRun walks all child TaskRuns of a PipelineRun and
// collects artifact entries.
func ExtractFromPipelineRun(client *rest.RESTClient, pr *pipelinev1.PipelineRun, keychain authn.Keychain) ([]ArtifactEntry, error) {
	var entries []ArtifactEntry

	for _, child := range pr.Status.ChildReferences {
		if child.Kind != "TaskRun" && child.Kind != "" {
			continue
		}

		tr, err := tekton.GetTaskRun(client, pr.Namespace, child.Name)
		if err != nil {
			log.Printf("warning: cannot fetch TaskRun %s: %v", child.Name, err)
			continue
		}

		taskName := child.PipelineTaskName
		created := ""
		if tr.CreationTimestamp != (metav1.Time{}) {
			created = tr.CreationTimestamp.Format("2006-01-02T15:04:05Z")
		}

		if tr.Status.Artifacts == nil {
			continue
		}

		entries = append(entries, processValues(tr.Status.Artifacts.Outputs, taskName, created, keychain)...)
		entries = append(entries, processValues(tr.Status.Artifacts.Inputs, taskName, created, keychain)...)
	}

	return entries, nil
}

func processValues(arts []pipelinev1.Artifact, taskName, created string, keychain authn.Keychain) []ArtifactEntry {
	var entries []ArtifactEntry
	for _, art := range arts {
		for _, val := range art.Values {
			loc := locationFromValue(val)
			size := val.Size

			if art.Subject {
				entries = append(entries, ArtifactEntry{
					Name:     val.Uri,
					Type:     art.Name,
					Location: val.Uri,
					Size:     size,
					Created:  created,
					Task:     taskName,
				})
				continue
			}

			fileNames := resolveFileNames(val, keychain)
			switch {
			case len(fileNames) == 1:
				entries = append(entries, ArtifactEntry{
					Name:     fileNames[0],
					Type:     art.Name,
					Location: loc,
					Size:     size,
					Created:  created,
					Task:     taskName,
				})
			default:
				entries = append(entries, ArtifactEntry{
					Name:     art.Name + ".tar.gz",
					Type:     art.Name,
					Location: loc,
					Size:     size,
					Created:  created,
					Task:     taskName,
				})
			}
		}
	}
	return entries
}

func resolveFileNames(val pipelinev1.ArtifactValue, keychain authn.Keychain) []string {
	raw, err := FetchRawContent(val, keychain)
	if err != nil || raw == nil {
		if err != nil {
			log.Printf("warning: failed to fetch content: %v", err)
		}
		return nil
	}
	files, err := ExtractTarGz(raw)
	if err != nil {
		log.Printf("warning: failed to extract archive: %v", err)
		return nil
	}
	names := make([]string, 0, len(files))
	for n := range files {
		names = append(names, n)
	}
	return names
}

func locationFromValue(v pipelinev1.ArtifactValue) string {
	if v.Ref != nil && v.Ref.Location != "" {
		return v.Ref.Location
	}
	if v.Inline != "" {
		return "inline"
	}
	return "unknown"
}
