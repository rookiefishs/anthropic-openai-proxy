package proxy

import "net/http"

func setUpstreamAuthHeaders(header http.Header, key string) {
	token := normalizeBearerToken(key)
	if token == "" {
		return
	}
	header.Set("x-api-key", token)
	header.Set("Authorization", "Bearer "+token)
}
