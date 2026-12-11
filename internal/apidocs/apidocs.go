// Package apidocs builds data-info's OpenAPI document from Go types and serves it with
// Swagger UI. Documented routes are registered through a Router, which records each route's
// description as it adds the route, so the document cannot name a route that isn't served.
// The document is assembled in memory on first request; there is no generated file.
package apidocs

import (
	"fmt"
	"net/http"
	"reflect"
	"strings"
	"sync"

	"github.com/cyverse-de/data-info/internal/apierror"
	"github.com/labstack/echo/v4"
	"github.com/swaggest/jsonschema-go"
	"github.com/swaggest/openapi-go"
	"github.com/swaggest/openapi-go/openapi3"
	"github.com/swaggest/swgui"
	"github.com/swaggest/swgui/v5emb"
)

const (
	// SpecPath is where the raw OpenAPI document is served.
	SpecPath = "/swagger.json"

	// UIPath is where Swagger UI is served.
	UIPath = "/docs"
)

// Operation documents one route. Path uses OpenAPI's {name} placeholders. Input is a struct
// whose fields are tagged `path`, `query` or `json` to say where each value arrives.
type Operation struct {
	Method      string
	Path        string
	Summary     string
	Description string
	Tags        []string

	// Wildcard names the parameter that captures the rest of the path, for routes that echo
	// matches with a trailing *. Path must end in that {name}, and the handler reads it as
	// c.Param("*").
	Wildcard string

	// Style is the route's error style. The Router applies it to the route, so the statuses
	// and content types the document gives are the ones the route answers with.
	Style apierror.Style

	Input     any
	Responses []Response
}

// Response documents one status a route answers with. A nil Body means the DE error
// envelope. Which statuses a failure maps to depends on the route's Style, so each route
// lists its own.
type Response struct {
	Status int
	Body   any

	// Untyped marks an error the route answers with no Content-Type, which is how StyleOK
	// routes send every error other than a request-validation failure.
	Untyped bool
}

// OK documents a 200 response carrying body.
func OK(body any) Response { return Response{Status: http.StatusOK, Body: body} }

// Errors documents statuses that answer with the DE error envelope.
func Errors(statuses ...int) []Response {
	responses := make([]Response, len(statuses))
	for i, status := range statuses {
		responses[i] = Response{Status: status}
	}
	return responses
}

// UntypedErrors documents statuses that answer with the DE error envelope and no
// Content-Type.
func UntypedErrors(statuses ...int) []Response {
	responses := Errors(statuses...)
	for i := range responses {
		responses[i].Untyped = true
	}
	return responses
}

// EchoPath is the route pattern echo registers for op: {name} becomes :name, and the
// wildcard parameter becomes *.
func (op Operation) EchoPath() string {
	segments := strings.Split(op.Path, "/")
	for i, segment := range segments {
		name, ok := strings.CutPrefix(segment, "{")
		if !ok {
			continue
		}
		name = strings.TrimSuffix(name, "}")
		if name == op.Wildcard {
			segments[i] = "*"
		} else {
			segments[i] = ":" + name
		}
	}
	return strings.Join(segments, "/")
}

// Router registers documented routes on an echo server and collects their descriptions.
type Router struct {
	e   *echo.Echo
	ops []Operation
}

// NewRouter wraps e.
func NewRouter(e *echo.Echo) *Router { return &Router{e: e} }

// Add registers h for op and records op for the document.
func (r *Router) Add(op Operation, h echo.HandlerFunc, m ...echo.MiddlewareFunc) {
	if op.Style != apierror.StyleTrap {
		m = append([]echo.MiddlewareFunc{apierror.WithStyle(op.Style)}, m...)
	}
	r.e.Add(op.Method, op.EchoPath(), h, m...)
	r.ops = append(r.ops, op)
}

// Operations returns every operation registered so far.
func (r *Router) Operations() []Operation { return r.ops }

// Info is the document's descriptive header.
type Info struct {
	Title       string
	Description string
	Version     string
}

// errorBody is the DE error envelope. Which detail keys appear beside error_code depends on
// the code and the endpoint, so only the two common ones are named. OpenAPI 3.0 objects
// accept undeclared keys by default, which covers the rest.
type errorBody struct {
	ErrorCode errorCode `json:"error_code" type:"string" required:"true" description:"Names the failure."`
	Reason    string    `json:"reason,omitempty" description:"Why the request failed, for request-validation failures and for most errors from StyleOK endpoints."`
	Message   string    `json:"message,omitempty" description:"What went wrong, for unexpected errors from other endpoints."`
}

// errorCode is a documentation-only stand-in for apierror.Code that lists every code
// data-info can emit as the schema's enum.
type errorCode string

// Enum implements the jsonschema enum hook.
func (errorCode) Enum() []any {
	codes := append(apierror.EmittedCodes(), apierror.ErrUncheckedException)
	names := make([]any, len(codes))
	for i, code := range codes {
		names[i] = string(code)
	}
	return names
}

// Build assembles the OpenAPI 3 document for ops.
func Build(info Info, ops []Operation) ([]byte, error) {
	r := openapi3.NewReflector()

	// Schemas are named for their Go package by default, which says nothing to a reader.
	r.DefaultOptions = append(r.DefaultOptions, jsonschema.InterceptDefName(func(_ reflect.Type, defaultDefName string) string {
		for _, prefix := range []string{"Handlers", "Apidocs"} {
			defaultDefName = strings.TrimPrefix(defaultDefName, prefix)
		}
		return defaultDefName
	}))

	spec := r.SpecEns()
	spec.Info.WithTitle(info.Title).WithDescription(info.Description).WithVersion(info.Version)

	for _, op := range ops {
		if err := addOperation(r, op); err != nil {
			return nil, fmt.Errorf("documenting %s %s: %w", op.Method, op.Path, err)
		}
	}

	return spec.MarshalJSON()
}

func addOperation(r *openapi3.Reflector, op Operation) error {
	oc, err := r.NewOperationContext(op.Method, op.Path)
	if err != nil {
		return err
	}

	oc.SetSummary(op.Summary)
	oc.SetDescription(op.Description)
	oc.SetTags(op.Tags...)

	if op.Input != nil {
		oc.AddReqStructure(op.Input)
	}

	for _, resp := range op.Responses {
		if resp.Untyped {
			// OpenAPI can only attach a schema to a media type, so a body sent without one is
			// described in prose instead.
			oc.AddRespStructure(nil, openapi.WithHTTPStatus(resp.Status), func(cu *openapi.ContentUnit) {
				cu.Description = "The DE error envelope, a JSON object naming the failure in error_code, " +
					"sent without a Content-Type header."
			})
			continue
		}

		body := resp.Body
		if body == nil {
			body = errorBody{}
		}
		oc.AddRespStructure(body, openapi.WithHTTPStatus(resp.Status))
	}

	return r.AddOperation(oc)
}

// Mount serves the document for r's operations at SpecPath and Swagger UI at UIPath. Call it
// after every route is registered. The document is built on its first request, so a route
// description that cannot be reflected fails that request rather than the service.
func Mount(r *Router, info Info) {
	build := sync.OnceValues(func() ([]byte, error) { return Build(info, r.Operations()) })

	r.e.GET(SpecPath, func(c echo.Context) error {
		spec, err := build()
		if err != nil {
			return fmt.Errorf("building the OpenAPI document: %w", err)
		}
		return c.Blob(http.StatusOK, echo.MIMEApplicationJSON, spec)
	})

	// Every URL the UI uses is relative, so it keeps working when a proxy serves data-info
	// under a path prefix.
	ui := echo.WrapHandler(v5emb.NewHandlerWithConfig(swgui.Config{
		Title:            info.Title,
		SwaggerJSON:      ".." + SpecPath,
		BasePath:         "./",
		InternalBasePath: UIPath + "/",
	}))
	r.e.GET(UIPath, func(c echo.Context) error {
		return c.Redirect(http.StatusFound, strings.TrimPrefix(UIPath, "/")+"/")
	})
	r.e.GET(UIPath+"/*", ui)
}
