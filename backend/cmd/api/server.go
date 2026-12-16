package main

import (
	"context"
	"time"

	"github.com/shauryagupta3/TicketRush/backend/internal/apigen"
	"github.com/shauryagupta3/TicketRush/backend/internal/auth"
	"github.com/shauryagupta3/TicketRush/backend/internal/events"
	"github.com/shauryagupta3/TicketRush/backend/internal/inventory"
	"github.com/shauryagupta3/TicketRush/backend/internal/platform/buildinfo"
	"github.com/shauryagupta3/TicketRush/backend/internal/venues"
)

// Every module names its handler type Handler. Embedding two types with the
// same name would give server two fields called Handler, so each one is
// embedded through a local alias, whose name becomes the field name.
type (
	authHandler      = auth.Handler
	venuesHandler    = venues.Handler
	eventsHandler    = events.Handler
	publishHandler   = events.PublishHandler
	inventoryHandler = inventory.Handler
)

// server implements every operation in backend/api/openapi.yaml.
//
// Each module provides a handler type with the methods for its own
// operations, and server embeds them all. If an operation in the spec has no
// method, this file does not compile: the assertion below makes the compiler
// check the contract.
type server struct {
	metaHandler
	*authHandler
	*venuesHandler
	*eventsHandler
	*publishHandler
	*inventoryHandler
}

var _ apigen.StrictServerInterface = server{}

// Modules meet through small interfaces declared by the module that needs
// them; main.go wires the implementations, and these lines make the
// compiler check that they fit.
var _ events.SeatAvailability = (*inventory.Service)(nil)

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
