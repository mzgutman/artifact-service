package main

import (
	"crypto/tls"
	"log"
	"net/http"
	"os"

	"github.com/google/go-containerregistry/pkg/authn"
	"github.com/openshift-pipelines/artifact-service/pkg/artifacts"
	"github.com/openshift-pipelines/artifact-service/pkg/handler"
	"github.com/openshift-pipelines/artifact-service/pkg/tekton"
	"k8s.io/client-go/kubernetes"
	"k8s.io/client-go/rest"
	"k8s.io/client-go/tools/clientcmd"
)

func main() {
	client, err := tekton.NewClient()
	if err != nil {
		log.Fatalf("failed to create Tekton client: %v", err)
	}

	keychain := buildKeychain()

	mux := http.NewServeMux()
	handler.Register(mux, client, keychain)

	port := os.Getenv("PORT")
	if port == "" {
		port = "8080"
	}

	tlsCert := os.Getenv("TLS_CERT")
	tlsKey := os.Getenv("TLS_KEY")
	if tlsCert == "" {
		tlsCert = "/etc/tls/private/tls.crt"
	}
	if tlsKey == "" {
		tlsKey = "/etc/tls/private/tls.key"
	}

	server := &http.Server{
		Addr:    ":" + port,
		Handler: handler.CORSMiddleware(mux),
	}

	if _, err := os.Stat(tlsCert); err == nil {
		server.TLSConfig = &tls.Config{
			MinVersion: tls.VersionTLS12,
		}
		log.Printf("artifact-server listening on https://:%s", port)
		log.Fatal(server.ListenAndServeTLS(tlsCert, tlsKey))
	} else {
		log.Printf("TLS certs not found at %s, falling back to HTTP on :%s", tlsCert, port)
		log.Fatal(server.ListenAndServe())
	}
}

func buildKeychain() authn.Keychain {
	namespace, err := os.ReadFile("/var/run/secrets/kubernetes.io/serviceaccount/namespace")
	if err != nil {
		log.Printf("not running in-cluster (cannot read namespace): %v, using default keychain", err)
		return authn.DefaultKeychain
	}

	saName := os.Getenv("SERVICE_ACCOUNT")
	if saName == "" {
		saName = "artifact-service"
	}
	log.Printf("keychain: namespace=%q serviceAccount=%q", string(namespace), saName)

	config, err := rest.InClusterConfig()
	if err != nil {
		log.Printf("failed to get in-cluster config, trying kubeconfig: %v", err)
		kubeconfig := os.Getenv("KUBECONFIG")
		if kubeconfig == "" {
			log.Printf("no KUBECONFIG set, using default keychain")
			return authn.DefaultKeychain
		}
		config, err = clientcmd.BuildConfigFromFlags("", kubeconfig)
		if err != nil {
			log.Printf("failed to build kubeconfig: %v, using default keychain", err)
			return authn.DefaultKeychain
		}
	}

	clientset, err := kubernetes.NewForConfig(config)
	if err != nil {
		log.Printf("failed to create kubernetes client: %v, using default keychain", err)
		return authn.DefaultKeychain
	}

	kc, err := artifacts.NewK8sKeychain(clientset, string(namespace), saName)
	if err != nil {
		log.Printf("failed to create K8s keychain: %v, using default keychain", err)
		return authn.DefaultKeychain
	}

	log.Printf("using K8s keychain for SA %s/%s", string(namespace), saName)
	return kc
}
