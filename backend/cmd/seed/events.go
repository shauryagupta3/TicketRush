package main

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"

	"github.com/shauryagupta3/TicketRush/backend/internal/events"
	"github.com/shauryagupta3/TicketRush/backend/internal/venues"
)

// demoEvent is one event the demo seed creates, timed relative to the
// moment the seed runs so the demo always shows every sale state.
type demoEvent struct {
	title       string
	description string
	category    string
	venue       string
	startsIn    time.Duration
	saleOpensIn time.Duration // negative: the sale is already open
	highDemand  bool
	tiers       []events.TierInput
	// tierOf names the tier a venue section is sold at.
	tierOf func(section string) string
	// draft events are left unpublished (only the organizer sees them).
	draft bool
}

const day = 24 * time.Hour

// arenaTiers prices Demo Arena: floor dearest, the balcony cheapest.
func arenaTiers(section string) string {
	switch section {
	case "Floor":
		return "Platinum"
	case "Left Stand", "Right Stand":
		return "Gold"
	default:
		return "Silver"
	}
}

// stadiumTiers prices Mega Stadium: the lower bowl's four middle wedges
// face the stage head on, the rest of the lower bowl next, the upper bowl
// cheapest.
func stadiumTiers(section string) string {
	switch section {
	case "Lower 4", "Lower 5", "Lower 6", "Lower 7":
		return "Platinum"
	}
	if strings.HasPrefix(section, "Lower") {
		return "Gold"
	}
	return "Silver"
}

func threeTiers(platinum, gold, silver int64) []events.TierInput {
	return []events.TierInput{
		{Name: "Platinum", PricePaise: platinum, Color: "#7c3aed"},
		{Name: "Gold", PricePaise: gold, Color: "#d4a017"},
		{Name: "Silver", PricePaise: silver, Color: "#64748b"},
	}
}

// demoEvents returns the demo catalogue: something on sale, something with
// a countdown, a high-demand sale on the 20,000-seat stadium (the waiting
// room demo of later steps) and a draft.
func demoEvents() []demoEvent {
	return []demoEvent{
		{
			title:       "Monsoon Beats Live",
			description: "An evening of indie and electronic acts under one roof.",
			category:    "music", venue: "Demo Arena",
			startsIn: 14 * day, saleOpensIn: -day,
			tiers: threeTiers(350000, 200000, 90000), tierOf: arenaTiers,
		},
		{
			title:       "Founders Tech Summit",
			description: "Talks and panels on building products in India.",
			category:    "conference", venue: "Demo Arena",
			startsIn: 45 * day, saleOpensIn: -2 * day,
			tiers: threeTiers(500000, 300000, 150000), tierOf: arenaTiers,
		},
		{
			title:       "Stand-up Saturday",
			description: "Five comics, one night. Ticket sales open soon.",
			category:    "comedy", venue: "Demo Arena",
			startsIn: 21 * day, saleOpensIn: 3 * day,
			tiers: threeTiers(150000, 100000, 50000), tierOf: arenaTiers,
		},
		{
			title:       "City Derby Final",
			description: "The season's final. High demand: buyers queue in a waiting room when the sale opens.",
			category:    "sports", venue: "Mega Stadium",
			startsIn: 30 * day, saleOpensIn: 2 * time.Hour, highDemand: true,
			tiers: threeTiers(600000, 250000, 80000), tierOf: stadiumTiers,
		},
		{
			title:       "Winter Theatre Festival",
			description: "Still being planned.",
			category:    "theatre", venue: "Demo Arena",
			startsIn: 60 * day, saleOpensIn: 20 * day,
			tiers: threeTiers(250000, 150000, 70000), tierOf: arenaTiers, draft: true,
		},
	}
}

// seedEvents creates the demo events that do not exist yet (by title, among
// the organizer's events), as the organizer in octx, through the same
// services and rules as the API: create, set tiers, publish.
func (s seeder) seedEvents(octx context.Context, venueIDs map[string]uuid.UUID) error {
	have, err := s.ownEventTitles(octx)
	if err != nil {
		return err
	}
	now := time.Now().UTC().Truncate(time.Minute)
	for _, de := range demoEvents() {
		if have[de.title] {
			s.printf("event %-27q exists, skipped", de.title)
			continue
		}
		venueID, ok := venueIDs[de.venue]
		if !ok {
			return fmt.Errorf("event %q: venue %q not found", de.title, de.venue)
		}
		venue, err := s.venues.Venue(octx, venueID)
		if err != nil {
			return fmt.Errorf("event %q: %w", de.title, err)
		}
		highDemand := de.highDemand
		ev, err := s.events.Create(octx, events.NewEvent{
			VenueID:     venueID,
			Title:       de.title,
			Description: de.description,
			Category:    de.category,
			StartsAt:    now.Add(de.startsIn),
			SaleOpensAt: now.Add(de.saleOpensIn),
			HighDemand:  &highDemand,
		})
		if err != nil {
			return fmt.Errorf("create event %q: %w", de.title, err)
		}
		if _, err := s.events.SetTiers(octx, ev.ID, tiersFor(de, venue)); err != nil {
			return fmt.Errorf("set tiers of %q: %w", de.title, err)
		}
		if de.draft {
			s.printf("event %-27q created as a draft", de.title)
			continue
		}
		start := time.Now()
		pub, err := s.publish.Publish(octx, ev.ID)
		if err != nil {
			return fmt.Errorf("publish %q: %w", de.title, err)
		}
		s.printf("event %-27q created and published: %d seats in %s",
			de.title, pub.Seats, time.Since(start).Round(time.Millisecond))
	}
	return nil
}

// tiersFor maps every section of the venue to its tier.
func tiersFor(de demoEvent, venue venues.Venue) events.TiersInput {
	in := events.TiersInput{Tiers: de.tiers, Sections: make([]events.SectionInput, len(venue.Sections))}
	for i, sec := range venue.Sections {
		in.Sections[i] = events.SectionInput{SectionID: sec.ID, Tier: de.tierOf(sec.Name)}
	}
	return in
}

// ownEventTitles returns the titles of every event of the organizer.
func (s seeder) ownEventTitles(octx context.Context) (map[string]bool, error) {
	titles := map[string]bool{}
	cursor := ""
	for {
		page, err := s.events.ListOwn(octx, cursor, 50)
		if err != nil {
			return nil, fmt.Errorf("list events: %w", err)
		}
		for _, e := range page.Items {
			titles[e.Title] = true
		}
		if page.NextCursor == "" {
			return titles, nil
		}
		cursor = page.NextCursor
	}
}
