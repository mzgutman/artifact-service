// Package tekton provides a lightweight REST client for fetching Tekton
// PipelineRun and TaskRun resources from the Kubernetes API server.
// It supports both in-cluster and kubeconfig-based authentication.
package tekton

import (
	"context"
	"encoding/json"
	"fmt"
	"os"

	pipelinev1 "github.com/tektoncd/pipeline/pkg/apis/pipeline/v1"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/apimachinery/pkg/runtime/schema"
	"k8s.io/apimachinery/pkg/runtime/serializer"
	"k8s.io/client-go/rest"
	"k8s.io/client-go/tools/clientcmd"
)

var tektonGV = schema.GroupVersion{Group: "tekton.dev", Version: "v1"}

// NewClient creates a Tekton REST client. It tries kubeconfig first
// (from KUBECONFIG env or ~/.kube/config), then falls back to in-cluster config.
func NewClient() (*rest.RESTClient, error) {
	var cfg *rest.Config
	var err error

	kubeconfig := os.Getenv("KUBECONFIG")
	if kubeconfig == "" {
		home, _ := os.UserHomeDir()
		kubeconfig = home + "/.kube/config"
	}

	cfg, err = clientcmd.BuildConfigFromFlags("", kubeconfig)
	if err != nil {
		cfg, err = rest.InClusterConfig()
		if err != nil {
			return nil, fmt.Errorf("cannot create k8s config: %w", err)
		}
	}

	scheme := runtime.NewScheme()
	codecs := serializer.NewCodecFactory(scheme)

	cfg.GroupVersion = &tektonGV
	cfg.APIPath = "/apis"
	cfg.NegotiatedSerializer = codecs.WithoutConversion()

	return rest.RESTClientFor(cfg)
}

// GetPipelineRun fetches a single PipelineRun by namespace and name.
func GetPipelineRun(client *rest.RESTClient, namespace, name string) (*pipelinev1.PipelineRun, error) {
	raw, err := client.Get().
		Namespace(namespace).
		Resource("pipelineruns").
		Name(name).
		DoRaw(context.Background())
	if err != nil {
		return nil, err
	}
	var pr pipelinev1.PipelineRun
	if err := json.Unmarshal(raw, &pr); err != nil {
		return nil, err
	}
	return &pr, nil
}

// GetTaskRun fetches a single TaskRun by namespace and name.
func GetTaskRun(client *rest.RESTClient, namespace, name string) (*pipelinev1.TaskRun, error) {
	raw, err := client.Get().
		Namespace(namespace).
		Resource("taskruns").
		Name(name).
		DoRaw(context.Background())
	if err != nil {
		return nil, err
	}
	var tr pipelinev1.TaskRun
	if err := json.Unmarshal(raw, &tr); err != nil {
		return nil, err
	}
	return &tr, nil
}

// FindArtifactValue locates a specific artifact by task name and artifact name
// from the PipelineRun's child TaskRuns.
func FindArtifactValue(client *rest.RESTClient, pr *pipelinev1.PipelineRun, taskName, artifactName string) (*pipelinev1.ArtifactValue, error) {
	for _, child := range pr.Status.ChildReferences {
		if child.Kind != "TaskRun" && child.Kind != "" {
			continue
		}
		if child.PipelineTaskName != taskName {
			continue
		}

		tr, err := GetTaskRun(client, pr.Namespace, child.Name)
		if err != nil {
			return nil, fmt.Errorf("cannot fetch TaskRun %s: %w", child.Name, err)
		}
		if tr.Status.Artifacts == nil {
			return nil, fmt.Errorf("no artifacts in TaskRun %s", child.Name)
		}

		for _, arts := range [][]pipelinev1.Artifact{tr.Status.Artifacts.Outputs, tr.Status.Artifacts.Inputs} {
			for _, art := range arts {
				if art.Name == artifactName && len(art.Values) > 0 {
					return &art.Values[0], nil
				}
			}
		}
	}
	return nil, fmt.Errorf("artifact %q not found in task %q", artifactName, taskName)
}
