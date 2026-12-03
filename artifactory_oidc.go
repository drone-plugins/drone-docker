package docker

import (
	"context"
	"fmt"
	"net/http"
	"os"
	"runtime"
	"strings"

	"github.com/drone-plugins/drone-docker/internal/artifactory"
)

const dockerConfigEnv = "DOCKER_CONFIG"

type (
	// ArtifactoryOIDC contains the inputs for JFrog Artifactory OIDC
	// authentication. When none of them are set, the plugin keeps its standard
	// authentication behaviour.
	ArtifactoryOIDC struct {
		ServerURL    string // JFrog Artifactory URL used for the token exchange
		IDToken      string // OIDC ID token issued by Harness
		ProviderName string // JFrog OIDC provider name
		ProjectKey   string // Optional JFrog project key
	}

	preparedArtifactoryOIDC struct {
		Registries          []string
		Username            string
		AccessToken         string
		SameOriginBaseImage bool
	}
)

var exchangeArtifactoryOIDCCredential = func(
	ctx context.Context,
	client *http.Client,
	endpoint string,
	subjectToken string,
	providerName string,
	projectKey string,
) (artifactory.Credential, error) {
	return (artifactory.ExchangeClient{HTTPClient: client}).Exchange(
		ctx,
		endpoint,
		subjectToken,
		providerName,
		projectKey,
	)
}

func (p *Plugin) artifactoryOIDCInputs() artifactory.Inputs {
	return artifactory.Inputs{
		ServerURL:            p.ArtifactoryOIDC.ServerURL,
		IDToken:              p.ArtifactoryOIDC.IDToken,
		ProviderName:         p.ArtifactoryOIDC.ProviderName,
		ProjectKey:           p.ArtifactoryOIDC.ProjectKey,
		Registry:             p.Login.Registry,
		Repository:           p.Build.Repo,
		DockerConfigOverride: p.Login.Config,
		Username:             p.Login.Username,
		Password:             p.Login.Password,
		AccessToken:          p.Login.AccessToken,
		BaseImageRegistry:    p.BaseImageRegistry,
		BaseImageUsername:    p.BaseImageUsername,
		BaseImagePassword:    p.BaseImagePassword,
	}
}

func (p *Plugin) usesArtifactoryOIDC() bool {
	return artifactory.HasOIDCInputs(p.artifactoryOIDCInputs())
}

// useIsolatedDockerConfig points DOCKER_CONFIG at a new private directory so
// the JFrog access token written by docker login is never shared with other
// steps on the same host. The returned function removes the directory and
// restores the previous DOCKER_CONFIG value.
func useIsolatedDockerConfig() (func(), error) {
	directory, err := os.MkdirTemp("", "harness-docker-oidc-config-*")
	if err != nil {
		return nil, fmt.Errorf("secure Docker config directory is unavailable for JFrog OIDC")
	}
	previous, hadPrevious := os.LookupEnv(dockerConfigEnv)
	if err := os.Setenv(dockerConfigEnv, directory); err != nil {
		os.RemoveAll(directory)
		return nil, fmt.Errorf("secure Docker config directory is unavailable for JFrog OIDC")
	}
	return func() {
		if err := os.RemoveAll(directory); err != nil {
			fmt.Printf("Could not remove Docker config directory %q: %v\n", directory, err)
		}
		if hadPrevious {
			os.Setenv(dockerConfigEnv, previous)
		} else {
			os.Unsetenv(dockerConfigEnv)
		}
	}, nil
}

func (p *Plugin) prepareArtifactoryOIDC(ctx context.Context) error {
	inputs := p.artifactoryOIDCInputs()
	if !artifactory.HasOIDCInputs(inputs) {
		return nil
	}
	if err := validateSecureDockerConfigDirectory(os.Getenv(dockerConfigEnv)); err != nil {
		return err
	}
	if err := artifactory.ValidateInputs(inputs); err != nil {
		return err
	}
	destination, err := artifactory.ValidateDestination(
		inputs.ServerURL,
		inputs.Registry,
		inputs.Repository,
	)
	if err != nil {
		return err
	}
	endpoint, err := artifactory.ResolveTokenEndpoint(inputs.ServerURL)
	if err != nil {
		return err
	}
	credential, err := exchangeArtifactoryOIDCCredential(
		ctx,
		artifactory.NewExchangeHTTPClient(),
		endpoint,
		inputs.IDToken,
		inputs.ProviderName,
		inputs.ProjectKey,
	)
	if err != nil {
		return err
	}

	registries := []string{destination.Registry}
	for _, image := range p.Build.CacheFrom {
		// Only send JFrog credentials to cache images on the JFrog origin.
		// Anything else keeps today's anonymous, best-effort pull.
		sameOrigin, err := artifactory.RepositoryMatchesServerOrigin(inputs.ServerURL, image)
		if err != nil || !sameOrigin {
			continue
		}
		authority := strings.SplitN(image, "/", 2)[0]
		if !containsString(registries, authority) {
			registries = append(registries, authority)
		}
	}

	sameOriginBaseImage := false
	if inputs.BaseImageRegistry != "" {
		sameOriginBaseImage, err = artifactory.RegistryMatchesServerOrigin(
			inputs.ServerURL,
			inputs.BaseImageRegistry,
		)
		if err != nil {
			return err
		}
	}

	p.artifactoryOIDC = &preparedArtifactoryOIDC{
		Registries:          registries,
		Username:            credential.Username,
		AccessToken:         credential.AccessToken,
		SameOriginBaseImage: sameOriginBaseImage,
	}
	return nil
}

func validateSecureDockerConfigDirectory(path string) error {
	if path == "" {
		return fmt.Errorf("secure Docker config directory is required for JFrog OIDC")
	}
	info, err := os.Stat(path)
	if err != nil || !info.IsDir() {
		return fmt.Errorf("secure Docker config directory is unavailable for JFrog OIDC")
	}
	if runtime.GOOS != "windows" && info.Mode().Perm() != 0700 {
		return fmt.Errorf("secure Docker config directory must use 0700 permissions for JFrog OIDC")
	}
	return nil
}

func containsString(values []string, candidate string) bool {
	for _, value := range values {
		if value == candidate {
			return true
		}
	}
	return false
}
