// Copyright 2026 High Five Labs
// SPDX-License-Identifier: Apache-2.0

package extensions

import (
	"net/http"

	"github.com/highfivelabs/krm-rest-runtime/rest"
)

// Vendor is how the manager reaches Baseten's management API. Its paths
// carry their own /v1 prefix, so the base URL is the host alone. It takes a
// workspace API key with management scope as a bearer token (the spec's
// BearerAuth; the legacy "Api-Key <key>" scheme is also accepted).
var Vendor = &rest.Vendor{
	Name:           "baseten",
	DefaultBaseURL: "https://api.baseten.co",
	// AllowedHosts: under the "public" endpoint policy (--endpoints), only
	// these.
	AllowedHosts:   []string{"api.baseten.co"},
	CredentialKeys: []string{"apiKey"},
	Authorize:      func(r *http.Request, c map[string]string) { r.Header.Set("Authorization", "Bearer "+c["apiKey"]) },
}
