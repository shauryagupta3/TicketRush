package main

import (
	"context"
	"time"

	"github.com/shauryagupta3/TicketRush/backend/internal/apigen"
	"github.com/shauryagupta3/TicketRush/backend/internal/auth"
	"github.com/shauryagupta3/TicketRush/backend/internal/platform/buildinfo"
)

// server implements every operation in backend/api/openapi.yaml.
//
// Each module provides a handler type with the methods for its own
// operations, and server embeds them all. If an operation in the spec has no
// method, this file does not compile: the assertion below makes the compiler
// check the contract.
type server struct {
	metaHandler
	*auth.Handler
}

var _ apigen.StrictServerInterface = server{}

// metaHandler serves the "meta" operations: information about the service.
type metaHandler struct {
	environment string
	now         func() time.Time
}

// GetVersion reports the running build. It cannot fail, but the error result
// is part of the generated interface.
//
//nolint:unparam // signature fixed by apigen.StrictServerInterface
func (h metaHandler) GetVersion(_ context.Context, _ apigen.GetVersionRequestObject) (apigen.GetVersionResponseObject, error) {
	return apigen.GetVersion200JSONResponse{
		Version:     buildinfo.Version,
		Commit:      buildinfo.Commit(),
		GoVersion:   buildinfo.GoVersion(),
		Environment: apigen.VersionEnvironment(h.environment),
		ServerTime:  h.now().UTC(),
	}, nil
}
