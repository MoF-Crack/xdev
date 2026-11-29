package remote

import (
	"fmt"
	"net/http"
)

// Test-only observer: invoke the installed routing callback; never send a request.
func CrossCheckProxy(req *http.Request) (string, error) {
	tr, ok := httpClient.Transport.(*http.Transport)
	if !ok || tr.Proxy == nil {
		return "", fmt.Errorf("transport not configured")
	}
	u, err := tr.Proxy(req)
	if err != nil || u == nil {
		return "", err
	}
	return u.String(), nil
}
