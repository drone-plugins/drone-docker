package artifactory

import (
	"net/http"
	"net/url"
	"os"

	"golang.org/x/net/http/httpproxy"
)

// NewExchangeHTTPClient returns the HTTP client for the JFrog OIDC token
// exchange. It uses the same proxy as docker login and push: the standard
// proxy variables first, then the HARNESS_* values that Harness Cloud Secure
// Connect provides. NO_PROXY is honoured.
func NewExchangeHTTPClient() *http.Client {
	transport := http.DefaultTransport.(*http.Transport).Clone()
	transport.Proxy = proxyFromEnvironment()
	return &http.Client{Transport: transport, Timeout: exchangeTimeout}
}

func proxyFromEnvironment() func(*http.Request) (*url.URL, error) {
	proxy := (&httpproxy.Config{
		HTTPProxy:  firstEnv("HTTP_PROXY", "http_proxy", "HARNESS_HTTP_PROXY"),
		HTTPSProxy: firstEnv("HTTPS_PROXY", "https_proxy", "HARNESS_HTTPS_PROXY"),
		NoProxy:    firstEnv("NO_PROXY", "no_proxy", "HARNESS_NO_PROXY"),
	}).ProxyFunc()
	return func(req *http.Request) (*url.URL, error) {
		return proxy(req.URL)
	}
}

func firstEnv(keys ...string) string {
	for _, key := range keys {
		if value := os.Getenv(key); value != "" {
			return value
		}
	}
	return ""
}
