package artifacts

import (
	"context"
	"encoding/json"
	"fmt"
	"log"
	"net/url"
	"strings"
	"sync"
	"time"

	"github.com/google/go-containerregistry/pkg/authn"
	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/client-go/kubernetes"
)

// dockerConfigJSON mirrors the structure of a .dockerconfigjson secret.
type dockerConfigJSON struct {
	Auths map[string]dockerConfigEntry `json:"auths"`
}

type dockerConfigEntry struct {
	Auth     string `json:"auth,omitempty"`
	Username string `json:"username,omitempty"`
	Password string `json:"password,omitempty"`
}

// k8sKeychain resolves registry credentials from Kubernetes imagePullSecrets
// linked to the service account. Credentials are cached and refreshed
// periodically so secret updates take effect without a restart.
type k8sKeychain struct {
	client    kubernetes.Interface
	namespace string
	saName    string

	mu      sync.RWMutex
	configs []dockerConfigJSON
	lastRef time.Time
	ttl     time.Duration
}

// NewK8sKeychain creates a keychain that reads imagePullSecrets from the
// given service account. Credentials are cached for 5 minutes.
func NewK8sKeychain(client kubernetes.Interface, namespace, serviceAccount string) (authn.Keychain, error) {
	kc := &k8sKeychain{
		client:    client,
		namespace: namespace,
		saName:    serviceAccount,
		ttl:       5 * time.Minute,
	}
	if err := kc.refresh(); err != nil {
		return nil, fmt.Errorf("loading pull secrets for SA %s/%s: %w", namespace, serviceAccount, err)
	}
	return kc, nil
}

func (k *k8sKeychain) refresh() error {
	ctx := context.Background()
	sa, err := k.client.CoreV1().ServiceAccounts(k.namespace).Get(ctx, k.saName, metav1.GetOptions{})
	if err != nil {
		return fmt.Errorf("get service account: %w", err)
	}

	var configs []dockerConfigJSON
	for _, ref := range sa.ImagePullSecrets {
		secret, err := k.client.CoreV1().Secrets(k.namespace).Get(ctx, ref.Name, metav1.GetOptions{})
		if err != nil {
			log.Printf("warning: cannot read imagePullSecret %q: %v", ref.Name, err)
			continue
		}
		cfg, err := parseDockerSecret(secret)
		if err != nil {
			log.Printf("warning: cannot parse imagePullSecret %q: %v", ref.Name, err)
			continue
		}
		configs = append(configs, *cfg)
	}

	k.mu.Lock()
	k.configs = configs
	k.lastRef = time.Now()
	k.mu.Unlock()
	return nil
}

func parseDockerSecret(secret *corev1.Secret) (*dockerConfigJSON, error) {
	var data []byte
	switch secret.Type {
	case corev1.SecretTypeDockerConfigJson:
		data = secret.Data[corev1.DockerConfigJsonKey]
	case corev1.SecretTypeDockercfg:
		raw := secret.Data[corev1.DockerConfigKey]
		// Wrap legacy .dockercfg format into .dockerconfigjson
		wrapped := dockerConfigJSON{Auths: map[string]dockerConfigEntry{}}
		if err := json.Unmarshal(raw, &wrapped.Auths); err != nil {
			return nil, fmt.Errorf("parse .dockercfg: %w", err)
		}
		return &wrapped, nil
	default:
		return nil, fmt.Errorf("unsupported secret type %s", secret.Type)
	}
	if len(data) == 0 {
		return nil, fmt.Errorf("empty %s key", corev1.DockerConfigJsonKey)
	}
	var cfg dockerConfigJSON
	if err := json.Unmarshal(data, &cfg); err != nil {
		return nil, fmt.Errorf("parse .dockerconfigjson: %w", err)
	}
	return &cfg, nil
}

// Resolve implements authn.Keychain.
func (k *k8sKeychain) Resolve(target authn.Resource) (authn.Authenticator, error) {
	k.mu.RLock()
	expired := time.Since(k.lastRef) > k.ttl
	k.mu.RUnlock()

	if expired {
		if err := k.refresh(); err != nil {
			log.Printf("warning: failed to refresh pull secrets: %v", err)
		}
	}

	k.mu.RLock()
	defer k.mu.RUnlock()

	registry := target.RegistryStr()
	log.Printf("keychain: resolving credentials for registry %q", registry)
	for _, cfg := range k.configs {
		for key, entry := range cfg.Auths {
			if registryMatch(key, registry) {
				log.Printf("keychain: matched secret key %q for registry %q", key, registry)
				return authn.FromConfig(authn.AuthConfig{
					Username: entry.Username,
					Password: entry.Password,
					Auth:     entry.Auth,
				}), nil
			}
		}
	}
	log.Printf("keychain: no credentials found for registry %q, using anonymous", registry)
	return authn.Anonymous, nil
}

// registryMatch checks if a Docker config auth key matches the target registry.
// Docker config keys can be URLs like "https://quay.io/v1/" or bare hosts like "quay.io".
func registryMatch(configKey, registry string) bool {
	host := configKey
	if strings.Contains(host, "://") {
		if u, err := url.Parse(host); err == nil {
			host = u.Host
		}
	}
	host = strings.TrimSuffix(host, "/")
	host = strings.Split(host, "/")[0]
	return strings.EqualFold(host, registry)
}
