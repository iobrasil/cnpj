package main

import (
	"embed"
	"net/http"
)

//go:embed web/index.html web/app.css web/app.js
var web embed.FS

// Only explicitly registered resources are served. No filesystem access,
// remote scripts, credential storage or third-party analytics.
func webAsset(name, contentType string) http.HandlerFunc {
	body, err := web.ReadFile("web/" + name)
	if err != nil {
		panic(err)
	}
	return func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", contentType)
		w.Header().Set("Content-Security-Policy", "default-src 'none'; script-src 'self'; style-src 'self'; connect-src 'self'; frame-ancestors 'none'; base-uri 'none'; form-action 'self'")
		_, _ = w.Write(body)
	}
}
