package docker

import (
	"context"
	"errors"
	"net/http"
	"os"
	"reflect"
	"runtime"
	"testing"

	"github.com/drone-plugins/drone-docker/internal/artifactory"
)

func secureDockerConfig(t *testing.T) string {
	t.Helper()
	dockerConfig := t.TempDir()
	if err := os.Chmod(dockerConfig, 0700); err != nil {
		t.Fatal(err)
	}
	t.Setenv(dockerConfigEnv, dockerConfig)
	return dockerConfig
}

func stubOIDCExchange(
	t *testing.T,
	exchange func(endpoint, idToken, providerName, projectKey string) (artifactory.Credential, error),
) {
	t.Helper()
	original := exchangeArtifactoryOIDCCredential
	t.Cleanup(func() { exchangeArtifactoryOIDCCredential = original })
	exchangeArtifactoryOIDCCredential = func(
		_ context.Context,
		_ *http.Client,
		endpoint string,
		idToken string,
		providerName string,
		projectKey string,
	) (artifactory.Credential, error) {
		return exchange(endpoint, idToken, providerName, projectKey)
	}
}

func validCredential() artifactory.Credential {
	return artifactory.Credential{
		Username:    "oidc-user",
		AccessToken: "jfrog-access-token",
		ExpiresIn:   3600,
	}
}

func oidcPlugin(serverURL, providerName, projectKey string) Plugin {
	return Plugin{
		Login: Login{Registry: "jfrog.example.com"},
		Build: Build{Repo: "jfrog.example.com/team/image"},
		ArtifactoryOIDC: ArtifactoryOIDC{
			ServerURL:    serverURL,
			IDToken:      "harness-token",
			ProviderName: providerName,
			ProjectKey:   projectKey,
		},
	}
}

func TestPrepareArtifactoryOIDCPreparesAuthentication(t *testing.T) {
	secureDockerConfig(t)

	exchangeCalls := 0
	stubOIDCExchange(t, func(endpoint, idToken, providerName, projectKey string) (artifactory.Credential, error) {
		exchangeCalls++
		if endpoint != "https://jfrog.example.com/access/api/v1/oidc/token" {
			t.Fatalf("endpoint = %q", endpoint)
		}
		if idToken != "harness-token" {
			t.Fatalf("ID token = %q", idToken)
		}
		if providerName != "harness" || projectKey != "project" {
			t.Fatalf("provider/project = %q/%q", providerName, projectKey)
		}
		return validCredential(), nil
	})

	plugin := oidcPlugin("https://jfrog.example.com/artifactory", "harness", "project")
	if err := plugin.prepareArtifactoryOIDC(context.Background()); err != nil {
		t.Fatalf("prepareArtifactoryOIDC() error = %v", err)
	}
	if exchangeCalls != 1 {
		t.Fatalf("exchange calls = %d, want 1", exchangeCalls)
	}
	if plugin.artifactoryOIDC == nil {
		t.Fatal("prepared Artifactory OIDC authentication is nil")
	}
	if want := []string{"jfrog.example.com"}; !reflect.DeepEqual(plugin.artifactoryOIDC.Registries, want) {
		t.Fatalf("registries = %#v, want %#v", plugin.artifactoryOIDC.Registries, want)
	}
	if plugin.artifactoryOIDC.Username != "oidc-user" ||
		plugin.artifactoryOIDC.AccessToken != "jfrog-access-token" {
		t.Fatal("prepared credentials do not match exchange response")
	}
	if plugin.artifactoryOIDC.SameOriginBaseImage {
		t.Fatal("SameOriginBaseImage = true without a base image registry")
	}
}

func TestArtifactoryOIDCExchangeUsesSecureConnectProxy(t *testing.T) {
	secureDockerConfig(t)
	for _, key := range []string{
		"HTTP_PROXY", "http_proxy", "HARNESS_HTTP_PROXY",
		"HTTPS_PROXY", "https_proxy",
		"NO_PROXY", "no_proxy", "HARNESS_NO_PROXY",
	} {
		t.Setenv(key, "")
	}
	t.Setenv("HARNESS_HTTPS_PROXY", "https://tunnel.example.com:7042")

	var exchangeClient *http.Client
	original := exchangeArtifactoryOIDCCredential
	t.Cleanup(func() { exchangeArtifactoryOIDCCredential = original })
	exchangeArtifactoryOIDCCredential = func(
		_ context.Context,
		client *http.Client,
		_ string,
		_ string,
		_ string,
		_ string,
	) (artifactory.Credential, error) {
		exchangeClient = client
		return validCredential(), nil
	}

	plugin := oidcPlugin("https://jfrog.example.com/artifactory", "harness", "")
	if err := plugin.prepareArtifactoryOIDC(context.Background()); err != nil {
		t.Fatalf("prepareArtifactoryOIDC() error = %v", err)
	}
	if exchangeClient == nil {
		t.Fatal("exchange HTTP client was not captured")
	}
	transport, ok := exchangeClient.Transport.(*http.Transport)
	if !ok {
		t.Fatalf("Transport = %T, want *http.Transport", exchangeClient.Transport)
	}
	req, err := http.NewRequest(http.MethodPost, "https://jfrog.example.com/access/api/v1/oidc/token", nil)
	if err != nil {
		t.Fatal(err)
	}
	proxy, err := transport.Proxy(req)
	if err != nil {
		t.Fatalf("Proxy() error = %v", err)
	}
	if proxy == nil || proxy.String() != "https://tunnel.example.com:7042" {
		t.Fatalf("Proxy() = %v, want Secure Connect tunnel", proxy)
	}
}

func TestPrepareArtifactoryOIDCRejectsPartialInputsBeforeExchange(t *testing.T) {
	secureDockerConfig(t)
	exchangeCalled := false
	stubOIDCExchange(t, func(string, string, string, string) (artifactory.Credential, error) {
		exchangeCalled = true
		return artifactory.Credential{}, errors.New("unexpected exchange")
	})

	plugin := oidcPlugin("", "harness", "")
	if err := plugin.prepareArtifactoryOIDC(context.Background()); err == nil {
		t.Fatal("prepareArtifactoryOIDC() error = nil, want partial OIDC error")
	}
	if exchangeCalled {
		t.Fatal("OIDC exchange occurred for partial inputs")
	}
	if plugin.artifactoryOIDC != nil {
		t.Fatal("OIDC authentication was prepared from partial inputs")
	}
}

func TestPrepareArtifactoryOIDCRejectsStaticCredentialsBeforeExchange(t *testing.T) {
	secureDockerConfig(t)
	exchangeCalled := false
	stubOIDCExchange(t, func(string, string, string, string) (artifactory.Credential, error) {
		exchangeCalled = true
		return validCredential(), nil
	})

	plugin := oidcPlugin("https://jfrog.example.com", "harness", "")
	plugin.Login.Username = "user"
	plugin.Login.Password = "password"
	if err := plugin.prepareArtifactoryOIDC(context.Background()); err == nil {
		t.Fatal("prepareArtifactoryOIDC() error = nil, want conflicting credentials error")
	}
	if exchangeCalled {
		t.Fatal("OIDC exchange occurred with conflicting static credentials")
	}
}

func TestPrepareArtifactoryOIDCRejectsCrossOriginDestinationBeforeExchange(t *testing.T) {
	secureDockerConfig(t)
	exchangeCalled := false
	stubOIDCExchange(t, func(string, string, string, string) (artifactory.Credential, error) {
		exchangeCalled = true
		return validCredential(), nil
	})

	plugin := oidcPlugin("https://jfrog.example.com", "harness", "")
	plugin.Login.Registry = "registry.example.com"
	plugin.Build.Repo = "registry.example.com/team/image"
	if err := plugin.prepareArtifactoryOIDC(context.Background()); err == nil {
		t.Fatal("prepareArtifactoryOIDC() error = nil, want cross-origin destination error")
	}
	if exchangeCalled {
		t.Fatal("OIDC exchange occurred for a cross-origin destination")
	}
}

func TestPrepareArtifactoryOIDCDoesNotFallbackWhenExchangeFails(t *testing.T) {
	secureDockerConfig(t)
	stubOIDCExchange(t, func(string, string, string, string) (artifactory.Credential, error) {
		return artifactory.Credential{}, errors.New("exchange failed")
	})

	plugin := oidcPlugin("https://jfrog.example.com", "harness", "")
	if err := plugin.prepareArtifactoryOIDC(context.Background()); err == nil {
		t.Fatal("prepareArtifactoryOIDC() error = nil, want exchange failure")
	}
	if plugin.artifactoryOIDC != nil {
		t.Fatal("OIDC authentication was prepared after the exchange failed")
	}
}

func TestPrepareArtifactoryOIDCScopesToSameOriginCacheImages(t *testing.T) {
	secureDockerConfig(t)
	stubOIDCExchange(t, func(string, string, string, string) (artifactory.Credential, error) {
		return validCredential(), nil
	})

	plugin := oidcPlugin("https://jfrog.example.com", "harness", "")
	plugin.Build.CacheFrom = []string{
		"jfrog.example.com:443/team/cache:latest", // same origin, other authority
		"jfrog.example.com/team/image:latest",     // same authority as destination
		"cache.example.com/team/cache:latest",     // different origin
		"alpine:3",                                // unqualified Docker Hub image
		"library/alpine",                          // unqualified Docker Hub image
	}
	if err := plugin.prepareArtifactoryOIDC(context.Background()); err != nil {
		t.Fatalf("prepareArtifactoryOIDC() error = %v", err)
	}
	want := []string{"jfrog.example.com", "jfrog.example.com:443"}
	if got := plugin.artifactoryOIDC.Registries; !reflect.DeepEqual(got, want) {
		t.Fatalf("registries = %#v, want %#v", got, want)
	}
}

func TestPrepareArtifactoryOIDCDetectsSameOriginBaseImage(t *testing.T) {
	tests := []struct {
		name     string
		registry string
		want     bool
	}{
		{name: "same origin", registry: "https://jfrog.example.com/v2/", want: true},
		{name: "different origin", registry: "https://index.docker.io/v1/", want: false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			secureDockerConfig(t)
			stubOIDCExchange(t, func(string, string, string, string) (artifactory.Credential, error) {
				return validCredential(), nil
			})

			plugin := oidcPlugin("https://jfrog.example.com", "harness", "")
			plugin.BaseImageRegistry = tt.registry
			if !tt.want {
				plugin.BaseImageUsername = "base-user"
				plugin.BaseImagePassword = "base-password"
			}
			if err := plugin.prepareArtifactoryOIDC(context.Background()); err != nil {
				t.Fatalf("prepareArtifactoryOIDC() error = %v", err)
			}
			if got := plugin.artifactoryOIDC.SameOriginBaseImage; got != tt.want {
				t.Fatalf("SameOriginBaseImage = %v, want %v", got, tt.want)
			}
		})
	}
}

func TestPrepareArtifactoryOIDCRejectsInsecureDockerConfigBeforeExchange(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("directory permissions are not checked on Windows")
	}
	dockerConfig := t.TempDir()
	if err := os.Chmod(dockerConfig, 0755); err != nil {
		t.Fatal(err)
	}
	t.Setenv(dockerConfigEnv, dockerConfig)

	exchangeCalled := false
	stubOIDCExchange(t, func(string, string, string, string) (artifactory.Credential, error) {
		exchangeCalled = true
		return validCredential(), nil
	})

	plugin := oidcPlugin("https://jfrog.example.com", "harness", "")
	if err := plugin.prepareArtifactoryOIDC(context.Background()); err == nil {
		t.Fatal("prepareArtifactoryOIDC() error = nil, want Docker config permission error")
	}
	if exchangeCalled {
		t.Fatal("OIDC exchange occurred with an insecure Docker config directory")
	}
}

func TestPrepareArtifactoryOIDCSkipsNonOIDCInvocation(t *testing.T) {
	exchangeCalled := false
	stubOIDCExchange(t, func(string, string, string, string) (artifactory.Credential, error) {
		exchangeCalled = true
		return artifactory.Credential{}, nil
	})

	plugin := Plugin{
		Login: Login{Registry: "registry.example.com", Username: "user", Password: "password"},
		Build: Build{Repo: "team/image"},
	}
	if plugin.usesArtifactoryOIDC() {
		t.Fatal("usesArtifactoryOIDC() = true for a non-OIDC invocation")
	}
	if err := plugin.prepareArtifactoryOIDC(context.Background()); err != nil {
		t.Fatalf("prepareArtifactoryOIDC() error = %v", err)
	}
	if exchangeCalled {
		t.Fatal("OIDC exchange occurred for a non-OIDC invocation")
	}
	if plugin.artifactoryOIDC != nil {
		t.Fatal("OIDC authentication was prepared for a non-OIDC invocation")
	}
}

func TestUseIsolatedDockerConfig(t *testing.T) {
	t.Run("restores previous value", func(t *testing.T) {
		t.Setenv(dockerConfigEnv, "/previous/docker/config")

		restore, err := useIsolatedDockerConfig()
		if err != nil {
			t.Fatalf("useIsolatedDockerConfig() error = %v", err)
		}
		directory := os.Getenv(dockerConfigEnv)
		if directory == "/previous/docker/config" {
			t.Fatal("DOCKER_CONFIG was not changed")
		}
		if err := validateSecureDockerConfigDirectory(directory); err != nil {
			t.Fatalf("isolated Docker config is not secure: %v", err)
		}

		restore()
		if got := os.Getenv(dockerConfigEnv); got != "/previous/docker/config" {
			t.Fatalf("DOCKER_CONFIG = %q after restore", got)
		}
		if _, err := os.Stat(directory); !os.IsNotExist(err) {
			t.Fatalf("isolated Docker config still exists: %v", err)
		}
	})

	t.Run("unsets when previously unset", func(t *testing.T) {
		t.Setenv(dockerConfigEnv, "")
		os.Unsetenv(dockerConfigEnv)

		restore, err := useIsolatedDockerConfig()
		if err != nil {
			t.Fatalf("useIsolatedDockerConfig() error = %v", err)
		}
		directory := os.Getenv(dockerConfigEnv)
		if err := os.WriteFile(directory+string(os.PathSeparator)+"config.json", []byte(`{}`), 0600); err != nil {
			t.Fatal(err)
		}

		restore()
		if _, set := os.LookupEnv(dockerConfigEnv); set {
			t.Fatal("DOCKER_CONFIG is still set after restore")
		}
		if _, err := os.Stat(directory); !os.IsNotExist(err) {
			t.Fatalf("isolated Docker config still exists: %v", err)
		}
	})
}
