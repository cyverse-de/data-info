package main

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"

	"github.com/cyverse-de/data-info/internal/apidocs"
	"github.com/cyverse-de/data-info/internal/icattest"
	"github.com/cyverse-de/data-info/internal/irodsclient"
	"github.com/sirupsen/logrus"
)

// fullDeps supplies enough for the data routes to register. Nothing here is called by the
// tests that use it, which inspect the router rather than reach a backend.
func fullDeps() Deps {
	return Deps{
		IRODSProbe: stubProber(nil),
		ICATProbe:  stubProber(nil),
		IRODS:      &irodsclient.Pool{},
		ICAT:       icattest.New(),
	}
}

// openAPIDoc is the part of the document these tests read.
type openAPIDoc struct {
	OpenAPI string `json:"openapi"`
	Info    struct {
		Version string `json:"version"`
	} `json:"info"`
	Paths      map[string]map[string]json.RawMessage `json:"paths"`
	Components struct {
		Schemas map[string]struct {
			Enum     []string `json:"enum"`
			Required []string `json:"required"`
		} `json:"schemas"`
	} `json:"components"`
}

func fetchDocument(t *testing.T, deps Deps) openAPIDoc {
	t.Helper()
	e := testServerWithDeps(t, deps)

	rec := httptest.NewRecorder()
	e.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, apidocs.SpecPath, nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("GET %s = %d, want 200: %s", apidocs.SpecPath, rec.Code, rec.Body.String())
	}

	var doc openAPIDoc
	if err := json.Unmarshal(rec.Body.Bytes(), &doc); err != nil {
		t.Fatalf("decoding document: %v", err)
	}
	return doc
}

func TestOpenAPIDocument(t *testing.T) {
	doc := fetchDocument(t, fullDeps())

	if !strings.HasPrefix(doc.OpenAPI, "3.") {
		t.Errorf("openapi = %q, want 3.x", doc.OpenAPI)
	}
	if doc.Info.Version != "1.2.3-test" {
		t.Errorf("info.version = %q, want the build version", doc.Info.Version)
	}

	for _, want := range []struct{ method, path string }{
		{"get", "/"},
		{"get", "/healthz"},
		{"get", "/readyz"},
		{"post", "/groups"},
		{"get", "/groups/{group-name}"},
	} {
		if _, ok := doc.Paths[want.path][want.method]; !ok {
			t.Errorf("%s %s is missing from the document", want.method, want.path)
		}
	}

	errorBody := doc.Components.Schemas["ErrorBody"]
	if !slices.Contains(errorBody.Required, "error_code") {
		t.Errorf("ErrorBody.required = %v, want error_code", errorBody.Required)
	}
	// Every documented 400 answers ERR_ILLEGAL_ARGUMENT, and any unrecognised error
	// ERR_UNCHECKED_EXCEPTION.
	codes := doc.Components.Schemas["ErrorCode"].Enum
	for _, code := range []string{"ERR_ILLEGAL_ARGUMENT", "ERR_UNCHECKED_EXCEPTION"} {
		if !slices.Contains(codes, code) {
			t.Errorf("ErrorCode enum is missing %s", code)
		}
	}

	if required := doc.Components.Schemas["CreateGroupInput"].Required; !slices.Contains(required, "name") {
		t.Errorf("CreateGroupInput.required = %v, want name", required)
	}
}

// TestStyleOKErrorsAreUntyped pins how the document describes a StyleOK route's 500, which
// the service sends with no Content-Type.
func TestStyleOKErrorsAreUntyped(t *testing.T) {
	doc := fetchDocument(t, fullDeps())

	var op struct {
		Responses map[string]struct {
			Content map[string]json.RawMessage `json:"content"`
		} `json:"responses"`
	}
	if err := json.Unmarshal(doc.Paths["/groups"]["post"], &op); err != nil {
		t.Fatalf("decoding POST /groups: %v", err)
	}

	if content := op.Responses["500"].Content; len(content) != 0 {
		t.Errorf("500 declares content %v, want none", content)
	}
	if _, ok := op.Responses["400"].Content["application/json"]; !ok {
		t.Error("400 should be documented as JSON, since request-validation failures carry a Content-Type")
	}
}

func TestSwaggerUIServed(t *testing.T) {
	e := testServer(t)

	rec := httptest.NewRecorder()
	e.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, apidocs.UIPath, nil))
	if rec.Code != http.StatusFound || rec.Header().Get("Location") != "docs/" {
		t.Errorf("GET %s = %d to %q, want a 302 to the relative docs/", apidocs.UIPath, rec.Code, rec.Header().Get("Location"))
	}

	rec = httptest.NewRecorder()
	e.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, apidocs.UIPath+"/", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("GET %s/ = %d, want 200", apidocs.UIPath, rec.Code)
	}
	page := rec.Body.String()
	// Relative URLs keep the page working behind a proxy that adds a path prefix.
	for _, want := range []string{`"../swagger.json"`, `href="./swagger-ui.css"`} {
		if !strings.Contains(page, want) {
			t.Errorf("the UI page does not contain %s", want)
		}
	}

	rec = httptest.NewRecorder()
	e.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, apidocs.UIPath+"/swagger-ui.css", nil))
	if rec.Code != http.StatusOK {
		t.Errorf("GET %s/swagger-ui.css = %d, want 200", apidocs.UIPath, rec.Code)
	}
}

// TestUndocumentedRoutes reports routes registered without a description. It only logs
// while the document is being filled in; once every route is described it should fail.
func TestUndocumentedRoutes(t *testing.T) {
	log := logrus.New()
	log.SetOutput(io.Discard)
	e, docs := buildRoutes(testConfig(t), "1.2.3-test", logrus.NewEntry(log), fullDeps())

	documented := map[string]bool{
		http.MethodGet + " " + apidocs.SpecPath:      true,
		http.MethodGet + " " + apidocs.UIPath:        true,
		http.MethodGet + " " + apidocs.UIPath + "/*": true,
	}
	for _, op := range docs.Operations() {
		documented[op.Method+" "+op.EchoPath()] = true
	}

	var missing []string
	for _, r := range e.Routes() {
		if key := r.Method + " " + r.Path; !documented[key] {
			missing = append(missing, key)
		}
	}
	t.Logf("%d routes still undocumented", len(missing))
}
