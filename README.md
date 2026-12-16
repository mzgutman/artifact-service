# Artifact Service

An HTTP server that exposes Tekton PipelineRun artifact data as a REST API. It reads
artifact metadata from PipelineRun and TaskRun status objects, resolves the actual
file contents (from inline base64 or OCI registry blobs), and serves them for listing
and download.

Built on top of the [Tekton Pipelines](https://github.com/tektoncd/pipeline) artifact
support introduced in [TEP-0192](https://github.com/tektoncd/community/blob/main/teps/0192-artifact-support.md)
and [TEP-0193](https://github.com/tektoncd/community/blob/main/teps/0193-artifact-content-support.md).

## API

### List Artifacts

```
GET /api/v1/pipelinerun/{namespace}/{pipelinerun-name}/artifacts
```

Returns metadata for all artifacts produced by the PipelineRun's tasks.

**Response:**

```json
{
  "pipelineRun": "build-and-test-s64d4",
  "namespace": "default",
  "artifacts": [
    {
      "name": "source.tar.gz",
      "type": "source",
      "location": "quay.io/user/tekton-artifacts/source@sha256:06d5...",
      "size": 113466,
      "created": "2026-12-01T05:42:55Z",
      "task": "git-clone"
    },
    {
      "name": "quay.io/user/tekton-artifacts:1.3@sha256:c62f...",
      "type": "built-image",
      "location": "quay.io/user/tekton-artifacts:1.3@sha256:c62f...",
      "size": 0,
      "created": "2026-12-01T05:43:10Z",
      "task": "build-image"
    },
    {
      "name": "junit-results.xml",
      "type": "test-results",
      "location": "inline",
      "size": 413,
      "created": "2026-12-01T05:43:10Z",
      "task": "run-tests"
    }
  ]
}
```

**Response fields per artifact:**

| Field      | Description                                                                 |
|------------|-----------------------------------------------------------------------------|
| `name`     | Resolved file name. Single file inside the archive shows the actual file name (e.g. `junit-results.xml`). Multiple files show `<artifact>.tar.gz`. Subject artifacts show the full URI. |
| `type`     | The artifact name as declared in the Task (e.g. `source`, `built-image`).   |
| `location` | Where the content lives: the full OCI reference for registry-backed artifacts, `inline` for base64-embedded content, or the URI for subject artifacts. |
| `size`     | Content size in bytes as reported in the PipelineRun status.                |
| `created`  | Timestamp when the TaskRun was created (ISO 8601).                          |
| `task`     | The PipelineTask name that produced this artifact.                          |

### Artifact Details

```
GET /api/v1/details/{namespace}/{pipelinerun-name}/{task}/{artifactName}
```

Returns the artifact metadata that lives on the OCI manifest in the registry
rather than in the run status: the recorded annotations (e.g.
`dev.tekton.artifact/*`) and the subject the artifact is attached to as a
referrer. Consumed by `tkn artifact describe`.

**Response:**

```json
{
  "annotations": {
    "dev.tekton.artifact/name": "source",
    "dev.tekton.artifact/pipelinerun": "build-and-test-pb4n4"
  },
  "subject": {
    "digest": "sha256:...",
    "mediaType": "application/vnd.oci.image.manifest.v1+json"
  }
}
```

| Scenario                                     | Response                              |
|----------------------------------------------|---------------------------------------|
| Registry-backed (OCI) artifact               | Annotations and subject, if recorded |
| Inline artifact                              | `{}` — no registry manifest to describe |
| Reference-only / subject artifact            | `{}`                                  |
| Artifact not found                           | `404`                                 |

### Download Artifact

```
GET /api/v1/download/{namespace}/{pipelinerun-name}/{task}/{artifactName}
```

Downloads the actual artifact content.

**Behavior:**

| Scenario                    | Response                                                |
|-----------------------------|---------------------------------------------------------|
| Archive contains 1 file     | Returns the file directly (`application/octet-stream`). |
| Archive contains many files | Returns a `.tar` archive (`application/x-tar`).         |
| Subject artifact            | Returns `400` -- subject artifacts are references, not downloadable content. |

**Examples:**

```bash
# Single file -- saves as junit-results.xml
curl -OJ http://localhost:8080/api/v1/download/default/build-and-test-s64d4/run-tests/test-results

# Multiple files -- saves as source.tar
curl -OJ http://localhost:8080/api/v1/download/default/build-and-test-s64d4/git-clone/source
```

Use `curl -OJ` so curl reads the `Content-Disposition` header and saves with the
correct filename.

### Health Checks

```
GET /healthz    # Liveness
GET /readyz     # Readiness
```

## How It Works

```
                                           +-------------------+
  UI / curl  ──► artifact-service ──────►   | Kubernetes API    |
                   │                       | (PipelineRun,     |
                   │                       |  TaskRun status)  |
                   │                       +-------------------+
                   │
                   ├──► inline artifact:   base64 decode → gunzip → untar → files
                   │
                   │                       +-------------------+
                   └──► OCI artifact:      | OCI Registry      |
                        registry blob  ──► | (quay.io, etc.)   |
                        fetch → gunzip     +-------------------+
                        → untar → files
                        (auth via imagePullSecrets on
                         the service account)
```

1. The server fetches the PipelineRun from the Kubernetes API.
2. For each child TaskRun, it reads `status.artifacts.outputs` and `status.artifacts.inputs`.
3. For the **list** endpoint, it resolves file names by peeking into the archive content.
4. For the **download** endpoint, it fetches the full content and streams it back.
5. **Subject artifacts** (e.g. built container images with `subject: true`) are treated as
   references -- the name and location are set to the URI, and download is not supported.

### Artifact Storage Types

| Storage   | How it works                                                        |
|-----------|---------------------------------------------------------------------|
| `inline`  | Small artifacts embedded as base64-encoded tar.gz in the TaskRun status. Decoded in-memory. |
| `OCI`     | Larger artifacts stored as blobs in an OCI registry. Fetched using [go-containerregistry](https://github.com/google/go-containerregistry) with credentials resolved from the service account's `imagePullSecrets`. |
| `subject` | Image references (e.g. a built container image). Not stored by Tekton -- the URI points to where the step pushed it. Not downloadable. |

## Deployment

### Prerequisites

- A Kubernetes cluster with [Tekton Pipelines](https://tekton.dev) installed.
- At least one PipelineRun with artifact-producing tasks.
- For OCI artifacts: registry credentials configured as `imagePullSecrets` on the service account (see [OCI Authentication](#oci-authentication)).

### OpenShift

OpenShift uses service-ca for automatic TLS and Routes for external access.

```bash
# Build and push the image
docker build -t <registry>/artifact-service:latest .
docker push <registry>/artifact-service:latest

# Update the image reference
sed -i 's|IMAGE_PLACEHOLDER|<registry>/artifact-service:latest|' config/400-deployment.yaml

# Deploy
kubectl apply -f config/

# Get the external URL
oc get route artifact-service -n artifact-service -o jsonpath='{.spec.host}'
```

The server runs with TLS on port 8443. The Route provides end-to-end encryption
via passthrough termination.

### Kind

Kind runs in HTTP mode (no TLS dependencies). Use [ko](https://ko.build) for building.

```bash
# Create a Kind cluster with ingress support
kind create cluster --config - <<EOF
kind: Cluster
apiVersion: kind.x-k8s.io/v1alpha4
nodes:
  - role: control-plane
    kubeadmConfigPatches:
      - |
        kind: InitConfiguration
        nodeRegistration:
          kubeletExtraArgs:
            node-labels: "ingress-ready=true"
    extraPortMappings:
      - containerPort: 80
        hostPort: 80
      - containerPort: 443
        hostPort: 443
EOF

# Install nginx ingress controller
kubectl apply -f https://raw.githubusercontent.com/kubernetes/ingress-nginx/main/deploy/static/provider/kind/deploy.yaml

# Create namespace and registry credentials
kubectl create namespace artifact-service
kubectl create secret docker-registry registry-creds \
  --docker-server=quay.io \
  --docker-username=<username> \
  --docker-password=<token> \
  -n artifact-service

# Deploy with ko
ko apply -f config/kind/

# Patch the service account with registry credentials
kubectl patch serviceaccount artifact-service \
  -n artifact-service \
  -p '{"imagePullSecrets": [{"name": "registry-creds"}]}'

# Access via port-forward
kubectl port-forward -n artifact-service svc/artifact-service 8080:8080
curl http://localhost:8080/api/v1/pipelinerun/{namespace}/{name}/artifacts
```

### OCI Authentication

The server authenticates to OCI registries (e.g. quay.io, ghcr.io) using
credentials from Kubernetes `imagePullSecrets` linked to its service account.
No Docker config files or volume mounts are needed.

**Setup:**

1. Create a docker-registry secret with your registry credentials:

```bash
kubectl create secret docker-registry registry-creds \
  --docker-server=quay.io \
  --docker-username=<username> \
  --docker-password=<token> \
  -n artifact-service
```

2. Patch the service account to reference the secret:

```bash
kubectl patch serviceaccount artifact-service \
  -n artifact-service \
  -p '{"imagePullSecrets": [{"name": "registry-creds"}]}'
```

The server reads the service account's `imagePullSecrets` at startup and
periodically refreshes them (every 5 minutes), so secret rotation takes
effect without a restart.

**How it works:**

- On startup, the server reads its namespace from the mounted service account
  token at `/var/run/secrets/kubernetes.io/serviceaccount/namespace`.
- It looks up the service account (default name: `artifact-service`, override
  with `SERVICE_ACCOUNT` env var) and reads all referenced `imagePullSecrets`.
- Both `kubernetes.io/dockerconfigjson` and `kubernetes.io/dockercfg` secret
  types are supported.
- Registry keys in the secret are normalized (e.g. `https://quay.io/v1/` matches
  `quay.io`), so standard Docker/Podman-generated secrets work without modification.
- When running outside a cluster (local development), the server falls back to
  the default Docker keychain (`~/.docker/config.json`).

### Local Development

```bash
# Run against your current kubeconfig
go run ./cmd/server/

# Server starts on http://localhost:8080
curl http://localhost:8080/api/v1/pipelinerun/default/my-pipelinerun/artifacts
```

## Configuration

All configuration is via environment variables:

| Variable         | Default                      | Description                              |
|------------------|------------------------------|------------------------------------------|
| `PORT`           | `8080`                       | Port to listen on.                       |
| `TLS_CERT`       | `/etc/tls/private/tls.crt`   | Path to TLS certificate. If the file exists, the server serves HTTPS; otherwise it falls back to HTTP. |
| `TLS_KEY`        | `/etc/tls/private/tls.key`   | Path to TLS private key.                 |
| `KUBECONFIG`      | `~/.kube/config`             | Path to kubeconfig. Falls back to in-cluster config if not found. |
| `SERVICE_ACCOUNT` | `artifact-service`           | Name of the Kubernetes service account whose `imagePullSecrets` provide OCI registry credentials. |
| `ALLOWED_ORIGIN`  | `*`                          | CORS `Access-Control-Allow-Origin` value. Set to your UI's origin in production. |

## RBAC

The server needs read access to PipelineRuns, TaskRuns, ServiceAccounts, and
Secrets (for resolving `imagePullSecrets`) across namespaces:

```yaml
apiVersion: rbac.authorization.k8s.io/v1
kind: ClusterRole
metadata:
  name: artifact-service
rules:
  - apiGroups: ["tekton.dev"]
    resources: ["pipelineruns", "taskruns"]
    verbs: ["get", "list", "watch"]
  - apiGroups: [""]
    resources: ["serviceaccounts", "secrets"]
    verbs: ["get"]
```

The `secrets` and `serviceaccounts` permissions are scoped to `get` only --
the server reads the service account to discover `imagePullSecrets` and reads
those secrets to extract registry credentials. It never lists, creates, or
modifies secrets.
