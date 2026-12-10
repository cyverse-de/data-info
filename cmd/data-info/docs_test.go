package main

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/cyverse-de/data-info/internal/apidocs"
	"github.com/cyverse-de/data-info/internal/icattest"
	"github.com/cyverse-de/data-info/internal/irodsclient"
	"github.com/sirupsen/logrus"
)

func TestDocsEndpoints(t *testing.T) {
	e := testServer(t)

	tests := []struct {
		name         string
		path         string
		wantStatus   int
		wantLocation string
		wantBody     string
	}{
		{name: "docs redirects to the UI", path: "/docs", wantStatus: http.StatusMovedPermanently, wantLocation: "/docs/"},
		{name: "UI page", path: "/docs/", wantStatus: http.StatusOK, wantBody: "swagger-ui"},
		{name: "UI loads our document", path: "/docs/swagger-initializer.js", wantStatus: http.StatusOK, wantBody: `url: "../swagger.json"`},
		{name: "UI assets", path: "/docs/swagger-ui-bundle.js", wantStatus: http.StatusOK, wantBody: "SwaggerUIBundle"},
		{name: "document", path: "/swagger.json", wantStatus: http.StatusOK, wantBody: `"swagger":"2.0"`},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			rec := httptest.NewRecorder()
			e.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, tt.path, nil))

			if rec.Code != tt.wantStatus {
				t.Fatalf("status = %d, want %d", rec.Code, tt.wantStatus)
			}
			if got := rec.Header().Get("Location"); got != tt.wantLocation {
				t.Errorf("Location = %q, want %q", got, tt.wantLocation)
			}
			if !strings.Contains(rec.Body.String(), tt.wantBody) {
				t.Errorf("body does not contain %q", tt.wantBody)
			}
		})
	}
}

func TestSpecVersionIsTheServiceVersion(t *testing.T) {
	doc, err := apidocs.Spec("1.2.3-test")
	if err != nil {
		t.Fatalf("Spec: %v", err)
	}
	var parsed struct {
		Info struct {
			Version string `json:"version"`
		} `json:"info"`
	}
	if err := json.Unmarshal(doc, &parsed); err != nil {
		t.Fatalf("decoding: %v", err)
	}
	if parsed.Info.Version != "1.2.3-test" {
		t.Errorf("info.version = %q, want %q", parsed.Info.Version, "1.2.3-test")
	}
}

// undocumentedRoutes are served but deliberately left out of the document.
var undocumentedRoutes = []string{
	"GET /docs",
	"GET /docs/*",
	"GET /docs/swagger-initializer.js",
	"GET /swagger.json",
	// The trailing-slash spelling of POST /data, kept for old clients.
	"POST /data/",
}

// TestSpecCoversRoutes fails when a route is added or removed without updating swagger.json.
func TestSpecCoversRoutes(t *testing.T) {
	log := logrus.New()
	log.SetOutput(io.Discard)
	// Neither backend is touched; they only need to be present for the data routes to mount.
	e := buildServer(testConfig(t), "1.2.3-test", logrus.NewEntry(log), Deps{
		IRODSProbe: stubProber(nil),
		ICATProbe:  stubProber(nil),
		ICAT:       icattest.New(),
		IRODS:      &irodsclient.Pool{},
	})

	param := regexp.MustCompile(`:([\w-]+)`)
	var served []string
	for _, r := range e.Routes() {
		key := r.Method + " " + r.Path
		if slices.Contains(undocumentedRoutes, key) {
			continue
		}
		// Every wildcard carries an iRODS path, and the document names it {path}.
		path := strings.Replace(param.ReplaceAllString(r.Path, "{$1}"), "*", "{path}", 1)
		served = append(served, r.Method+" "+path)
	}

	doc, err := apidocs.Spec("test")
	if err != nil {
		t.Fatalf("Spec: %v", err)
	}
	var parsed struct {
		Paths map[string]map[string]json.RawMessage `json:"paths"`
	}
	if err := json.Unmarshal(doc, &parsed); err != nil {
		t.Fatalf("decoding: %v", err)
	}
	var documented []string
	for path, ops := range parsed.Paths {
		for method := range ops {
			documented = append(documented, strings.ToUpper(method)+" "+path)
		}
	}

	for _, op := range served {
		if !slices.Contains(documented, op) {
			t.Errorf("%s is served but not in swagger.json", op)
		}
	}
	for _, op := range documented {
		if !slices.Contains(served, op) {
			t.Errorf("%s is in swagger.json but not served", op)
		}
	}
}
