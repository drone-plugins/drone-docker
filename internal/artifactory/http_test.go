package artifactory

import (
	"net/http"
	"net/http/httptest"
	"net/url"
	"testing"
)

const (
	testTokenEndpoint      = "https://jfrog.example.com/access/api/v1/oidc/token"
	testHarnessHTTPSProxy  = "https://u:p@tunnel.example.com:7042"
	testStandardHTTPSProxy = "http://std.example.com:3128"
)

var proxyEnvKeys = []string{
	"HTTP_PROXY", "http_proxy", "HARNESS_HTTP_PROXY",
	"HTTPS_PROXY", "https_proxy", "HARNESS_HTTPS_PROXY",
	"NO_PROXY", "no_proxy", "HARNESS_NO_PROXY",
}

func clearProxyEnv(t *testing.T) {
	t.Helper()
	for _, key := range proxyEnvKeys {
		t.Setenv(key, "")
	}
}

func TestNewExchangeHTTPClientProxy(t *testing.T) {
	tests := []struct {
		name string
		env  map[string]string
		want string
	}{
		{
			name: "uses Harness HTTPS proxy",
			env:  map[string]string{"HARNESS_HTTPS_PROXY": testHarnessHTTPSProxy},
			want: testHarnessHTTPSProxy,
		},
		{
			name: "standard variable wins",
			env: map[string]string{
				"HTTPS_PROXY":         testStandardHTTPSProxy,
				"HARNESS_HTTPS_PROXY": testHarnessHTTPSProxy,
			},
			want: testStandardHTTPSProxy,
		},
		{
			name: "Harness NO_PROXY bypasses",
			env: map[string]string{
				"HARNESS_HTTPS_PROXY": testHarnessHTTPSProxy,
				"HARNESS_NO_PROXY":    "jfrog.example.com,docker.io",
			},
		},
		{
			name: "standard NO_PROXY bypasses",
			env: map[string]string{
				"HARNESS_HTTPS_PROXY": testHarnessHTTPSProxy,
				"NO_PROXY":            ".example.com",
			},
		},
		{
			name: "no proxy env",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			clearProxyEnv(t)
			for key, value := range tt.env {
				t.Setenv(key, value)
			}

			got, err := exchangeProxy(t, NewExchangeHTTPClient())
			if err != nil {
				t.Fatalf("Proxy() error = %v", err)
			}
			if tt.want == "" {
				if got != nil {
					t.Fatalf("Proxy() = %q, want direct connection", got.Redacted())
				}
				return
			}
			if got == nil {
				t.Fatal("Proxy() = nil, want proxy")
			}
			if got.String() != tt.want {
				t.Fatalf("Proxy() = %q, want %q", got.Redacted(), tt.want)
			}
		})
	}
}

func TestNewExchangeHTTPClientShape(t *testing.T) {
	clearProxyEnv(t)

	client := NewExchangeHTTPClient()

	if client.Timeout != exchangeTimeout {
		t.Fatalf("Timeout = %v, want %v", client.Timeout, exchangeTimeout)
	}
	transport, ok := client.Transport.(*http.Transport)
	if !ok {
		t.Fatalf("Transport = %T, want *http.Transport", client.Transport)
	}
	if transport.Proxy == nil {
		t.Fatal("Transport.Proxy = nil, want proxy function")
	}
}

func exchangeProxy(t *testing.T, client *http.Client) (*url.URL, error) {
	t.Helper()
	transport, ok := client.Transport.(*http.Transport)
	if !ok {
		t.Fatalf("Transport = %T, want *http.Transport", client.Transport)
	}
	return transport.Proxy(httptest.NewRequest(http.MethodPost, testTokenEndpoint, nil))
}
