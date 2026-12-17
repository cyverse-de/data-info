// Package apidocs serves the service's Swagger 2.0 document and an interactive Swagger UI for it.
package apidocs

import (
	_ "embed"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"

	"github.com/labstack/echo/v4"
	swaggerfiles "github.com/swaggo/files/v2"
)

// The document began as the Clojure service's own /swagger.json, which the Go port matches. It
// is maintained by hand; TestSpecCoversRoutes in cmd/data-info fails when it and the router
// disagree.
//
//go:embed swagger.json
var spec []byte

// initializer replaces the swagger-ui-dist default, which loads the petstore example. The
// relative URL keeps the UI working however the service is reached, e.g. a port-forward.
const initializer = `window.onload = function() {
  window.ui = SwaggerUIBundle({
    url: "../swagger.json",
    dom_id: "#swagger-ui",
    deepLinking: true,
    presets: [SwaggerUIBundle.presets.apis, SwaggerUIStandalonePreset],
    plugins: [SwaggerUIBundle.plugins.DownloadUrl],
    layout: "StandaloneLayout"
  });
};
`

// Spec returns the Swagger document with info.version set to version.
func Spec(version string) ([]byte, error) {
	var doc map[string]any
	if err := json.Unmarshal(spec, &doc); err != nil {
		return nil, fmt.Errorf("decoding the embedded swagger document: %w", err)
	}
	info, ok := doc["info"].(map[string]any)
	if !ok {
		return nil, errors.New("the embedded swagger document has no info object")
	}
	info["version"] = version
	return json.Marshal(doc)
}

// Register mounts the document at /swagger.json and the UI at /docs/.
func Register(e *echo.Echo, version string) error {
	doc, err := Spec(version)
	if err != nil {
		return err
	}

	e.GET("/swagger.json", func(c echo.Context) error {
		return c.Blob(http.StatusOK, echo.MIMEApplicationJSON, doc)
	})
	e.GET("/docs", func(c echo.Context) error {
		// Relative, like the document URL, so the redirect also survives a path-prefixing proxy.
		return c.Redirect(http.StatusMovedPermanently, "docs/")
	})
	e.GET("/docs/swagger-initializer.js", func(c echo.Context) error {
		return c.Blob(http.StatusOK, echo.MIMEApplicationJavaScriptCharsetUTF8, []byte(initializer))
	})
	e.GET("/docs/*", echo.WrapHandler(http.StripPrefix("/docs/", http.FileServerFS(swaggerfiles.FS))))
	return nil
}
