package events

import (
	"context"
	"testing"

	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/shauryagupta3/TicketRush/backend/internal/apigen"
	"github.com/shauryagupta3/TicketRush/backend/internal/platform/identity"
	"github.com/shauryagupta3/TicketRush/backend/internal/platform/logging"
)

// fakeEventDetails stands in for the events handler's EventDetail.
type fakeEventDetails struct {
	asked []uuid.UUID
	err   error
}

func (f *fakeEventDetails) EventDetail(_ context.Context, id uuid.UUID) (apigen.EventDetail, error) {
	f.asked = append(f.asked, id)
	return apigen.EventDetail{Id: id, Title: "from the reader", Status: apigen.EventStatusPUBLISHED}, f.err
}

func TestPublishHandler_PublishesThenAnswersWithTheEventDetail(t *testing.T) {
	w := newPublishWorld(t)
	details := &fakeEventDetails{}
	h := NewPublishHandler(w.svc, details)

	res, err := h.PublishEvent(publishAs(w.organizer, identity.RoleOrganizer), apigen.PublishEventRequestObject{EventId: w.eventID})

	require.NoError(t, err)
	detail, ok := res.(apigen.PublishEvent200JSONResponse)
	require.True(t, ok, "%T", res)
	assert.Equal(t, "from the reader", detail.Title)
	assert.Equal(t, []uuid.UUID{w.eventID}, details.asked)
	assert.Equal(t, "PUBLISHED", publishEventStatus(t, w.db, w.eventID))
}

func TestPublishHandler_DoesNotReadDetailsWhenPublishFails(t *testing.T) {
	w := newPublishWorld(t)
	details := &fakeEventDetails{}
	h := NewPublishHandler(w.svc, details)

	_, err := h.PublishEvent(publishAs(uuid.New(), identity.RoleCustomer), apigen.PublishEventRequestObject{EventId: w.eventID})

	require.Error(t, err)
	assert.Empty(t, details.asked)
}

func TestPublishHandler_SeatMapWithCacheHeadersAndConditionalRequests(t *testing.T) {
	w := newPublishWorld(t)
	h := NewPublishHandler(w.svc, &fakeEventDetails{})
	_, err := w.svc.Publish(publishAs(w.organizer, identity.RoleOrganizer), w.eventID)
	require.NoError(t, err)
	ctx := context.Background()

	res, err := h.GetEventSeatMap(ctx, apigen.GetEventSeatMapRequestObject{EventId: w.eventID})
	require.NoError(t, err)
	full, ok := res.(apigen.GetEventSeatMap200JSONResponse)
	require.True(t, ok, "%T", res)
	assert.Equal(t, "public, max-age=86400", *full.Headers.CacheControl)
	etag := *full.Headers.ETag
	assert.Len(t, full.Body.SeatTier, 30)
	assert.Equal(t, []string{"Gold", "Silver"}, []string{full.Body.Tiers[0].Name, full.Body.Tiers[1].Name})
	assert.Equal(t, w.venue.ID, full.Body.VenueId)

	for _, inm := range []string{etag, "W/" + etag, `"other", ` + etag, "*"} {
		res, err = h.GetEventSeatMap(ctx, apigen.GetEventSeatMapRequestObject{EventId: w.eventID, Params: apigen.GetEventSeatMapParams{IfNoneMatch: &inm}})
		require.NoError(t, err)
		notModified, ok := res.(apigen.GetEventSeatMap304Response)
		require.True(t, ok, "If-None-Match %s: %T", inm, res)
		assert.Equal(t, etag, *notModified.Headers.ETag)
		assert.Equal(t, "public, max-age=86400", *notModified.Headers.CacheControl)
	}

	stale := `"0123456789abcdef0123456789abcdef"`
	res, err = h.GetEventSeatMap(ctx, apigen.GetEventSeatMapRequestObject{EventId: w.eventID, Params: apigen.GetEventSeatMapParams{IfNoneMatch: &stale}})
	require.NoError(t, err)
	assert.IsType(t, apigen.GetEventSeatMap200JSONResponse{}, res)
}

func TestPublishHandler_SeatMapOfADraftIsNotFound(t *testing.T) {
	w := newPublishWorld(t)
	h := NewPublishHandler(w.svc, &fakeEventDetails{})

	_, err := h.GetEventSeatMap(context.Background(), apigen.GetEventSeatMapRequestObject{EventId: w.eventID})

	require.ErrorIs(t, err, ErrEventNotFound)
}

func TestEventDetail_RendersThePublishedEvent(t *testing.T) {
	w := newPublishWorld(t)
	_, err := w.svc.Publish(publishAs(w.organizer, identity.RoleOrganizer), w.eventID)
	require.NoError(t, err)
	h := NewHandler(NewService(w.db, nil, logging.Discard()))

	d, err := h.EventDetail(context.Background(), w.eventID)

	require.NoError(t, err)
	assert.Equal(t, apigen.EventStatusPUBLISHED, d.Status)
	assert.Equal(t, apigen.SaleStateUPCOMING, d.SaleState)
	require.NotNil(t, d.SeatTotal)
	assert.Equal(t, 30, *d.SeatTotal)
	assert.NotNil(t, d.PublishedAt)
	require.NotNil(t, d.PriceFromPaise)
	assert.Equal(t, int64(100000), *d.PriceFromPaise)
	assert.Len(t, d.Tiers, 2)
	assert.Len(t, d.SectionTiers, 3)
	assert.Equal(t, w.venue.ID, d.Venue.Id)

	_, err = h.EventDetail(context.Background(), uuid.New())
	require.ErrorIs(t, err, ErrEventNotFound)
}
