package apigen_test

import (
	"context"
	"net/http"
	"strings"
	"testing"

	"github.com/getkin/kin-openapi/openapi3"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/shauryagupta3/TicketRush/backend/internal/apigen"
)

// These tests are the lint for backend/api/openapi.yaml: they enforce the
// conventions stated at the top of the file, so a forgotten rule fails CI
// instead of slipping through review.

func spec(t *testing.T) *openapi3.T {
	t.Helper()
	doc, err := apigen.GetSpec()
	require.NoError(t, err)
	return doc
}

func TestSpec_IsValidOpenAPI(t *testing.T) {
	require.NoError(t, spec(t).Validate(context.Background()))
}

func TestSpec_HasOneServerAtAPIv1(t *testing.T) {
	doc := spec(t)
	require.Len(t, doc.Servers, 1)
	assert.Equal(t, "/api/v1", doc.Servers[0].URL)
}

type operation struct {
	method, path string
	op           *openapi3.Operation
}

func operations(doc *openapi3.T) []operation {
	var ops []operation
	for path, item := range doc.Paths.Map() {
		for method, op := range item.Operations() {
			ops = append(ops, operation{method, path, op})
		}
	}
	return ops
}

func TestSpec_EveryOperationIsDocumented(t *testing.T) {
	seen := map[string]bool{}
	for _, o := range operations(spec(t)) {
		name := o.method + " " + o.path
		assert.NotEmpty(t, o.op.OperationID, "%s: operationId is required (it names the Go and TypeScript functions)", name)
		assert.False(t, seen[o.op.OperationID], "%s: duplicate operationId %q", name, o.op.OperationID)
		seen[o.op.OperationID] = true
		assert.NotEmpty(t, o.op.Summary, "%s: summary is required", name)
		assert.NotEmpty(t, o.op.Tags, "%s: at least one tag is required", name)
	}
}

// Security must be a visible decision on every operation: `[]` for public,
// `[{bearerAuth: []}]` for logged-in users. Inheriting a document default
// would hide it from the reader.
func TestSpec_EveryOperationStatesItsSecurity(t *testing.T) {
	doc := spec(t)
	for _, o := range operations(doc) {
		name := o.method + " " + o.path
		if !assert.NotNil(t, o.op.Security, "%s: set `security: []` (public) or `security: [{bearerAuth: []}]`", name) {
			continue
		}
		for _, requirement := range *o.op.Security {
			for scheme := range requirement {
				assert.Contains(t, doc.Components.SecuritySchemes, scheme, "%s: unknown security scheme %q", name, scheme)
			}
		}
	}
}

func TestSpec_EveryOperationDocumentsErrors(t *testing.T) {
	for _, o := range operations(spec(t)) {
		def := o.op.Responses.Default()
		if assert.NotNil(t, def, "%s %s: needs a `default` response ($ref: '#/components/responses/Error')", o.method, o.path) {
			assert.Equal(t, "#/components/responses/Error", def.Ref, "%s %s: default response must be the shared Error response", o.method, o.path)
		}
	}
}

func TestSpec_RequestBodiesRejectUnknownFields(t *testing.T) {
	for _, o := range operations(spec(t)) {
		if o.op.RequestBody == nil {
			continue
		}
		for mediaType, content := range o.op.RequestBody.Value.Content {
			assert.Equal(t, "application/json", mediaType, "%s %s: request bodies are JSON", o.method, o.path)
			checkClosed(t, o.method+" "+o.path+" body", content.Schema)
		}
	}
}

// checkClosed requires additionalProperties: false on every object schema,
// including nested ones, so a misspelled field is an error.
func checkClosed(t *testing.T, where string, ref *openapi3.SchemaRef) {
	t.Helper()
	if ref == nil || ref.Value == nil {
		return
	}
	s := ref.Value
	if s.Type.Is(openapi3.TypeObject) {
		closed := s.AdditionalProperties.Has != nil && !*s.AdditionalProperties.Has
		assert.True(t, closed, "%s: object schema must set additionalProperties: false", where)
		for name, prop := range s.Properties {
			checkClosed(t, where+"."+name, prop)
		}
	}
	if s.Type.Is(openapi3.TypeArray) {
		checkClosed(t, where+"[]", s.Items)
	}
}

func TestSpec_PathsAreLowercaseWithParameters(t *testing.T) {
	for _, o := range operations(spec(t)) {
		for _, segment := range strings.Split(strings.Trim(o.path, "/"), "/") {
			if strings.HasPrefix(segment, "{") {
				continue
			}
			assert.Equal(t, strings.ToLower(segment), segment, "%s: path segments are lower-case", o.path)
		}
		assert.Contains(t, []string{http.MethodGet, http.MethodPost, http.MethodPut, http.MethodPatch, http.MethodDelete}, o.method)
	}
}
