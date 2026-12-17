package handlers

import (
	"net/http"

	"github.com/cyverse-de/data-info/internal/apidocs"
	"github.com/cyverse-de/data-info/internal/apierror"
)

// The types below describe requests and responses for the OpenAPI document only. Handlers
// read their input from the echo context rather than from a typed value, so a field's tag
// says where it arrives: `query`, `path` or `json` for the body.

type statusQuery struct {
	Expecting string `query:"expecting" description:"A service name. Naming any service other than data-info answers 500 with the usual body, which is how the DE detects a misrouted request."`
}

type healthResponse struct {
	Status string `json:"status" example:"ok"`
}

type readyResponse struct {
	Ready    bool              `json:"ready"`
	Backends map[string]string `json:"backends" description:"Each backend's probe result: ok, not configured, or the failure."`
}

type userQuery struct {
	User string `query:"user" required:"true" description:"The account the request is made for."`
}

type groupPath struct {
	userQuery
	GroupName string `path:"group-name"`
}

type createGroupInput struct {
	userQuery
	groupRequest
}

// Route descriptions, registered through apidocs.Router so that each route's method, path
// and error style come from its description.
var (
	InfoOp = apidocs.Operation{
		Method:      http.MethodGet,
		Path:        "/",
		Summary:     "Service information",
		Description: "Reports the service's name, version and whether iRODS is reachable.",
		Tags:        []string{"status"},
		Input:       statusQuery{},
		Responses: append(
			[]apidocs.Response{apidocs.OK(statusResponse{}), {Status: http.StatusInternalServerError, Body: statusResponse{}}},
			apidocs.Errors(http.StatusBadRequest)...,
		),
	}

	HealthzOp = apidocs.Operation{
		Method:    http.MethodGet,
		Path:      "/healthz",
		Summary:   "Liveness probe",
		Tags:      []string{"status"},
		Responses: []apidocs.Response{apidocs.OK(healthResponse{})},
	}

	ReadyzOp = apidocs.Operation{
		Method:      http.MethodGet,
		Path:        "/readyz",
		Summary:     "Readiness probe",
		Description: "Checks the catalog database only. iRODS is left out so that probing does not spend the Data Store's connection budget.",
		Tags:        []string{"status"},
		Responses: []apidocs.Response{
			apidocs.OK(readyResponse{}),
			{Status: http.StatusServiceUnavailable, Body: readyResponse{}},
		},
	}

	CreateGroupOp = apidocs.Operation{
		Method:  http.MethodPost,
		Path:    "/groups",
		Summary: "Create a group",
		Tags:    []string{"groups"},
		Style:   apierror.StyleOK,
		Input:   createGroupInput{},
		Responses: append(
			[]apidocs.Response{apidocs.OK(groupResponse{}), {Status: http.StatusBadRequest}},
			apidocs.UntypedErrors(http.StatusInternalServerError)...,
		),
	}

	GetGroupOp = apidocs.Operation{
		Method:  http.MethodGet,
		Path:    "/groups/{group-name}",
		Summary: "Get a group and its members",
		Tags:    []string{"groups"},
		Style:   apierror.StyleOK,
		Input:   groupPath{},
		Responses: append(
			[]apidocs.Response{apidocs.OK(groupResponse{}), {Status: http.StatusBadRequest}},
			apidocs.UntypedErrors(http.StatusInternalServerError)...,
		),
	}
)
