package apidocs

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/cyverse-de/data-info/internal/apierror"
	"github.com/labstack/echo/v4"
)

func TestEchoPath(t *testing.T) {
	tests := []struct {
		name string
		op   Operation
		want string
	}{
		{"no parameters", Operation{Path: "/groups"}, "/groups"},
		{"root", Operation{Path: "/"}, "/"},
		{"one parameter", Operation{Path: "/groups/{group-name}"}, "/groups/:group-name"},
		{
			"several parameters",
			Operation{Path: "/data/{data-id}/permissions/{share-with}/{permission}"},
			"/data/:data-id/permissions/:share-with/:permission",
		},
		{
			"wildcard",
			Operation{Path: "/navigation/path/{zone}/{path}", Wildcard: "path"},
			"/navigation/path/:zone/*",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := tt.op.EchoPath(); got != tt.want {
				t.Errorf("EchoPath() = %q, want %q", got, tt.want)
			}
		})
	}
}

// TestRouterAppliesStyle checks that a route's error style comes from its description.
func TestRouterAppliesStyle(t *testing.T) {
	tests := []struct {
		name            string
		style           apierror.Style
		wantStatus      int
		wantContentType string
	}{
		{"trap style maps the code", apierror.StyleTrap, http.StatusNotFound, apierror.JSONContentType},
		{"ok style answers 500 with no content type", apierror.StyleOK, http.StatusInternalServerError, ""},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			e := echo.New()
			e.HTTPErrorHandler = apierror.HTTPErrorHandler(func(echo.Context, *apierror.Error, error) {})

			r := NewRouter(e)
			r.Add(Operation{Method: http.MethodGet, Path: "/things/{id}", Style: tt.style}, func(echo.Context) error {
				return apierror.New(apierror.ErrNotFound)
			})

			rec := httptest.NewRecorder()
			e.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/things/1", nil))

			if rec.Code != tt.wantStatus {
				t.Errorf("status = %d, want %d", rec.Code, tt.wantStatus)
			}
			if got := rec.Header().Get(echo.HeaderContentType); got != tt.wantContentType {
				t.Errorf("Content-Type = %q, want %q", got, tt.wantContentType)
			}
		})
	}
}

// badInput cannot be described: a channel has no JSON schema.
type badInput struct {
	Stream chan int `json:"stream"`
}

// TestBuildFailureSparesOtherRoutes checks that a route description that cannot be built
// fails only the document request.
func TestBuildFailureSparesOtherRoutes(t *testing.T) {
	e := echo.New()
	r := NewRouter(e)
	r.Add(Operation{Method: http.MethodPost, Path: "/things", Input: badInput{}}, func(c echo.Context) error {
		return c.NoContent(http.StatusNoContent)
	})

	if _, err := Build(Info{}, r.Operations()); err == nil {
		t.Fatal("Build succeeded, so this test no longer exercises a failure")
	}

	Mount(r, Info{Title: "test"})

	rec := httptest.NewRecorder()
	e.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, SpecPath, nil))
	if rec.Code != http.StatusInternalServerError {
		t.Errorf("GET %s = %d, want 500", SpecPath, rec.Code)
	}

	rec = httptest.NewRecorder()
	e.ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/things", nil))
	if rec.Code != http.StatusNoContent {
		t.Errorf("POST /things = %d, want 204", rec.Code)
	}
}
