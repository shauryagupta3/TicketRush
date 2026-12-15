package oapi_test

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/getkin/kin-openapi/openapi3"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/shauryagupta3/TicketRush/backend/internal/platform/apperr"
	"github.com/shauryagupta3/TicketRush/backend/internal/platform/httpx"
	"github.com/shauryagupta3/TicketRush/backend/internal/platform/logging"
	"github.com/shauryagupta3/TicketRush/backend/internal/platform/oapi"
)

const testSpec = `
openapi: 3.0.3
info: {title: test, version: "1"}
servers: [{url: /api/v1}]
paths:
  /things:
    post:
      operationId: createThing
      requestBody:
        required: true
        content:
          application/json:
            schema:
              type: object
              additionalProperties: false
              required: [name, seats]
              properties:
                name: {type: string, minLength: 1}
                seats:
                  type: array
                  minItems: 1
                  maxItems: 6
                  items: {type: integer, minimum: 0}
                kind: {type: string, enum: [a, b]}
                address:
                  type: object
                  additionalProperties: false
                  properties:
                    city: {type: string}
      responses:
        "201":
          description: created
          content:
            application/json:
              schema:
                type: object
                additionalProperties: false
                required: [id]
                properties:
                  id: {type: string}
    get:
      operationId: listThings
      parameters:
        - {name: limit, in: query, schema: {type: integer, minimum: 1, maximum: 100}}
      responses:
        "200": {description: ok}
  /things/{id}:
    get:
      operationId: getThing
      parameters:
        - {name: id, in: path, required: true, schema: {type: string, format: uuid}}
      responses:
        "200": {description: ok}
`

func loadSpec(t *testing.T) *openapi3.T {
	t.Helper()
	doc, err := openapi3.NewLoader().LoadFromData([]byte(testSpec))
	require.NoError(t, err)
	require.NoError(t, doc.Validate(context.Background()))
	return doc
}

// serve runs one request through the validator; reached reports whether the
// handler behind it ran.
func serve(t *testing.T, method, target, contentType, body string, maxBody int64) (rec *httptest.ResponseRecorder, reached bool) {
	t.Helper()
	mw, err := oapi.RequestValidator(loadSpec(t), maxBody, logging.Discard())
	require.NoError(t, err)
	h := mw(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		reached = true
		// The body must still be readable by the handler after validation.
		if r.Body != nil && r.Method == http.MethodPost {
			var v map[string]any
			require.NoError(t, json.NewDecoder(r.Body).Decode(&v))
		}
		w.WriteHeader(http.StatusNoContent)
	}))
	req := httptest.NewRequest(method, target, strings.NewReader(body))
	if contentType != "" {
		req.Header.Set("Content-Type", contentType)
	}
	rec = httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	return rec, reached
}

type errorBody struct {
	Error struct {
		Code    string `json:"code"`
		Details struct {
			Fields map[string]string `json:"fields"`
		} `json:"details"`
	} `json:"error"`
}

func decode(t *testing.T, rec *httptest.ResponseRecorder) errorBody {
	t.Helper()
	var b errorBody
	require.NoError(t, json.Unmarshal(rec.Body.Bytes(), &b), rec.Body.String())
	return b
}

func TestRequestValidator_ValidRequestsPassThrough(t *testing.T) {
	tests := []struct{ method, target, body string }{
		{http.MethodPost, "/api/v1/things", `{"name":"x","seats":[1,2],"kind":"a","address":{"city":"Pune"}}`},
		{http.MethodGet, "/api/v1/things?limit=10", ""},
		{http.MethodGet, "/api/v1/things/0193b1c2-7d4e-7f00-8000-000000000001", ""},
	}
	for _, tt := range tests {
		t.Run(tt.method+" "+tt.target, func(t *testing.T) {
			ct := ""
			if tt.body != "" {
				ct = "application/json"
			}
			rec, reached := serve(t, tt.method, tt.target, ct, tt.body, 1<<20)
			assert.True(t, reached, rec.Body.String())
			assert.Equal(t, http.StatusNoContent, rec.Code)
		})
	}
}

func TestRequestValidator_FieldErrors(t *testing.T) {
	tests := []struct {
		name   string
		body   string
		fields map[string]string
	}{
		{"missing required", `{"name":"x"}`, map[string]string{"seats": "is required"}},
		{"unknown field", `{"name":"x","seats":[1],"seatz":[2]}`, map[string]string{"seatz": "is not a known field"}},
		{"unknown nested field", `{"name":"x","seats":[1],"address":{"town":"Pune"}}`, map[string]string{"address.town": "is not a known field"}},
		{"wrong type", `{"name":"x","seats":"A1"}`, nil},
		{"too many items", `{"name":"x","seats":[1,2,3,4,5,6,7]}`, nil},
		{"empty string", `{"name":"","seats":[1]}`, nil},
		{"bad enum", `{"name":"x","seats":[1],"kind":"c"}`, nil},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			rec, reached := serve(t, http.MethodPost, "/api/v1/things", "application/json", tt.body, 1<<20)
			assert.False(t, reached)
			assert.Equal(t, http.StatusBadRequest, rec.Code)
			b := decode(t, rec)
			assert.Equal(t, "VALIDATION_FAILED", b.Error.Code)
			require.NotEmpty(t, b.Error.Details.Fields, rec.Body.String())
			for k, v := range tt.fields {
				assert.Equal(t, v, b.Error.Details.Fields[k], "field %q in %v", k, b.Error.Details.Fields)
			}
		})
	}
}

func TestRequestValidator_FieldNamesForTypedErrors(t *testing.T) {
	tests := map[string]struct{ body, field string }{
		"wrong type":     {`{"name":"x","seats":"A1"}`, "seats"},
		"too many items": {`{"name":"x","seats":[1,2,3,4,5,6,7]}`, "seats"},
		"bad item":       {`{"name":"x","seats":[1,-5]}`, "seats.1"},
		"empty string":   {`{"name":"","seats":[1]}`, "name"},
		"bad enum":       {`{"name":"x","seats":[1],"kind":"c"}`, "kind"},
	}
	for name, tt := range tests {
		t.Run(name, func(t *testing.T) {
			rec, _ := serve(t, http.MethodPost, "/api/v1/things", "application/json", tt.body, 1<<20)
			fields := decode(t, rec).Error.Details.Fields
			assert.Contains(t, fields, tt.field, "%v", fields)
		})
	}
}

func TestRequestValidator_ReportsSeveralProblemsAtOnce(t *testing.T) {
	rec, _ := serve(t, http.MethodPost, "/api/v1/things", "application/json", `{"name":"","seats":[],"extra":1}`, 1<<20)

	fields := decode(t, rec).Error.Details.Fields
	assert.Contains(t, fields, "name")
	assert.Contains(t, fields, "seats")
	assert.Contains(t, fields, "extra")
}

func TestRequestValidator_Parameters(t *testing.T) {
	rec, reached := serve(t, http.MethodGet, "/api/v1/things?limit=0", "", "", 1<<20)
	assert.False(t, reached)
	assert.Equal(t, http.StatusBadRequest, rec.Code)
	assert.Contains(t, decode(t, rec).Error.Details.Fields, "query.limit")

	rec, reached = serve(t, http.MethodGet, "/api/v1/things/not-a-uuid", "", "", 1<<20)
	assert.False(t, reached)
	assert.Contains(t, decode(t, rec).Error.Details.Fields, "path.id")
}

func TestRequestValidator_NeverSendsTheSchemaToTheClient(t *testing.T) {
	rec, _ := serve(t, http.MethodPost, "/api/v1/things", "application/json", `{"name":"","seats":"secret-value"}`, 1<<20)

	body := rec.Body.String()
	assert.NotContains(t, body, "Schema:")
	assert.NotContains(t, body, "secret-value", "submitted values are not echoed back")
	assert.NotContains(t, body, "additionalProperties")
}

func TestRequestValidator_AcceptsUUIDv7AndRejectsOtherStrings(t *testing.T) {
	_, reached := serve(t, http.MethodGet, "/api/v1/things/0193b1c2-7d4e-7f00-8000-000000000001", "", "", 1<<20)
	assert.True(t, reached, "UUIDv7 must pass (kin-openapi's default pattern only allows v1-v5)")

	_, reached = serve(t, http.MethodGet, "/api/v1/things/0193b1c2-7d4e-7f00-8000-00000000000", "", "", 1<<20)
	assert.False(t, reached, "one digit short")
}

func TestRequestValidator_RejectsBodyWhereNoneIsExpected(t *testing.T) {
	rec, reached := serve(t, http.MethodGet, "/api/v1/things", "application/json", `{"x":1}`, 1<<20)
	assert.False(t, reached)
	assert.Equal(t, http.StatusBadRequest, rec.Code)
}

func TestRequestValidator_ContentTypeAndSize(t *testing.T) {
	rec, reached := serve(t, http.MethodPost, "/api/v1/things", "text/plain", `{"name":"x","seats":[1]}`, 1<<20)
	assert.False(t, reached)
	assert.Equal(t, http.StatusUnsupportedMediaType, rec.Code)
	assert.Equal(t, "UNSUPPORTED_MEDIA_TYPE", decode(t, rec).Error.Code)

	rec, reached = serve(t, http.MethodPost, "/api/v1/things", "application/json", `{"name":"`+strings.Repeat("x", 200)+`","seats":[1]}`, 64)
	assert.False(t, reached)
	assert.Equal(t, http.StatusRequestEntityTooLarge, rec.Code)
	assert.Equal(t, "REQUEST_TOO_LARGE", decode(t, rec).Error.Code)

	rec, reached = serve(t, http.MethodPost, "/api/v1/things", "application/json", `{"name":`, 1<<20)
	assert.False(t, reached)
	assert.Equal(t, http.StatusBadRequest, rec.Code)
	assert.Equal(t, "VALIDATION_FAILED", decode(t, rec).Error.Code)
}

func TestErrorHandlers(t *testing.T) {
	logger := logging.Discard()
	errConflict := apperr.New(apperr.Conflict, "SEAT_UNAVAILABLE", "taken")

	rec := httptest.NewRecorder()
	oapi.ResponseErrorHandler(logger)(rec, httptest.NewRequest(http.MethodGet, "/", nil), errConflict)
	assert.Equal(t, http.StatusConflict, rec.Code)

	rec = httptest.NewRecorder()
	oapi.RequestErrorHandler(logger)(rec, httptest.NewRequest(http.MethodGet, "/", nil), assert.AnError)
	assert.Equal(t, http.StatusBadRequest, rec.Code)
	assert.Equal(t, "VALIDATION_FAILED", decode(t, rec).Error.Code)
}

func TestBaseURL(t *testing.T) {
	url, err := oapi.BaseURL(loadSpec(t))
	require.NoError(t, err)
	assert.Equal(t, "/api/v1", url)

	_, err = oapi.BaseURL(&openapi3.T{})
	assert.Error(t, err)
}

func TestValidateResponse(t *testing.T) {
	doc := loadSpec(t)
	ctx := context.Background()
	req := httptest.NewRequest(http.MethodPost, "/api/v1/things", nil)
	header := http.Header{"Content-Type": []string{"application/json"}}

	check := func(r *http.Request, status int, body string) (bool, error) {
		return oapi.ValidateResponse(ctx, doc, r, status, header, []byte(body))
	}

	checked, err := check(req, 201, `{"id":"1"}`)
	assert.True(t, checked)
	assert.NoError(t, err)

	checked, err = check(req, 201, `{"identifier":"1"}`)
	assert.True(t, checked)
	assert.Error(t, err, "wrong shape")

	_, err = check(req, 418, `{}`)
	assert.Error(t, err, "undocumented status")

	checked, err = check(httptest.NewRequest(http.MethodGet, "/healthz", nil), 200, "")
	assert.False(t, checked, "non-spec routes are not checked")
	assert.NoError(t, err)
}

// A client request carries an absolute URL with a host and port. If route
// lookup failed for those, ValidateResponse would silently skip every check
// and contract tests would pass without checking anything.
func TestValidateResponse_ChecksRequestsWithAbsoluteURLs(t *testing.T) {
	doc := loadSpec(t)
	req, err := http.NewRequestWithContext(context.Background(), http.MethodPost, "http://127.0.0.1:54321/api/v1/things", nil)
	require.NoError(t, err)
	header := http.Header{"Content-Type": []string{"application/json"}}

	checked, err := oapi.ValidateResponse(context.Background(), doc, req, 201, header, []byte(`{"identifier":"1"}`))
	assert.True(t, checked, "absolute URLs must still match the spec route")
	assert.Error(t, err)
}

const securitySpec = `
openapi: 3.0.3
info: {title: test, version: "1"}
servers: [{url: /api/v1}]
security: [{bearerAuth: []}]
components:
  securitySchemes:
    bearerAuth: {type: http, scheme: bearer}
paths:
  /public:
    get:
      security: []
      responses: {"200": {description: ok}}
  /private:
    get:
      security: [{bearerAuth: []}]
      responses: {"200": {description: ok}}
  /inherits:
    get:
      responses: {"200": {description: ok}}
`

func TestAuthRequirements(t *testing.T) {
	doc, err := openapi3.NewLoader().LoadFromData([]byte(securitySpec))
	require.NoError(t, err)

	req, err := oapi.AuthRequirements(doc)
	require.NoError(t, err)
	assert.Equal(t, map[string]bool{
		"GET /api/v1/public":   false,
		"GET /api/v1/private":  true,
		"GET /api/v1/inherits": true,
	}, req)
}

func TestRequiresAuth_DeniesByDefault(t *testing.T) {
	check := oapi.RequiresAuth(map[string]bool{"GET /api/v1/public": false, "GET /api/v1/private": true})

	routed := func(pattern string) bool {
		var result bool
		rt := httpx.NewRouter(logging.Discard())
		rt.HandleFunc(pattern, func(_ http.ResponseWriter, r *http.Request) { result = check(r) })
		path := strings.SplitN(pattern, " ", 2)[1]
		httpx.Chain(rt, httpx.AccessLog(logging.Discard())).ServeHTTP(httptest.NewRecorder(), httptest.NewRequest(http.MethodGet, path, nil))
		return result
	}

	assert.False(t, routed("GET /api/v1/public"))
	assert.True(t, routed("GET /api/v1/private"))
	assert.True(t, routed("GET /api/v1/not-in-the-spec"), "unknown routes are protected")
}
