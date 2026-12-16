package events

import (
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/stretchr/testify/assert"
)

func TestScheduleErrors(t *testing.T) {
	now := time.Date(2027, 1, 1, 12, 0, 0, 0, time.UTC)
	tests := []struct {
		name        string
		startsAt    time.Time
		saleOpensAt time.Time
		want        map[string]string
	}{
		{"valid", now.Add(48 * time.Hour), now.Add(time.Hour), map[string]string{}},
		{"sale may open in the past", now.Add(time.Hour), now.Add(-time.Hour), map[string]string{}},
		{"starts now is not the future", now, now.Add(-time.Hour), map[string]string{"starts_at": "must be in the future"}},
		{"starts in the past", now.Add(-time.Hour), now.Add(-2 * time.Hour), map[string]string{"starts_at": "must be in the future"}},
		{"sale opens at the start", now.Add(time.Hour), now.Add(time.Hour), map[string]string{"sale_opens_at": "must be before starts_at"}},
		{"sale opens after the start", now.Add(time.Hour), now.Add(2 * time.Hour), map[string]string{"sale_opens_at": "must be before starts_at"}},
		{"both wrong", now.Add(-time.Hour), now, map[string]string{"starts_at": "must be in the future", "sale_opens_at": "must be before starts_at"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			assert.Equal(t, tt.want, scheduleErrors(tt.startsAt, tt.saleOpensAt, now))
		})
	}
}

func TestPlanTiers(t *testing.T) {
	a, b := uuid.New(), uuid.New()
	gold := TierInput{Name: "Gold", PricePaise: 250000, Color: "#d4a017"}
	silver := TierInput{Name: "Silver", PricePaise: 100000, Color: "#c0c0c0"}

	tests := []struct {
		name string
		in   TiersInput
		want map[string]string
	}{
		{
			"valid; tier references ignore case and spaces",
			TiersInput{Tiers: []TierInput{gold, silver}, Sections: []SectionInput{{a, "gold"}, {b, " SILVER "}}},
			map[string]string{},
		},
		{
			"duplicate tier name in another case",
			TiersInput{Tiers: []TierInput{gold, {Name: " GOLD", PricePaise: 1, Color: "#000000"}}, Sections: []SectionInput{{a, "Gold"}}},
			map[string]string{"tiers.1.name": "is the name of another tier"},
		},
		{
			"blank tier name",
			TiersInput{Tiers: []TierInput{gold, {Name: "   ", PricePaise: 1, Color: "#000000"}}, Sections: []SectionInput{{a, "Gold"}}},
			map[string]string{"tiers.1.name": "must not be blank"},
		},
		{
			"section listed twice",
			TiersInput{Tiers: []TierInput{gold}, Sections: []SectionInput{{a, "Gold"}, {b, "Gold"}, {a, "Gold"}}},
			map[string]string{"sections.2.section_id": "is listed more than once"},
		},
		{
			"unknown tier",
			TiersInput{Tiers: []TierInput{gold}, Sections: []SectionInput{{a, "Platinum"}}},
			map[string]string{"sections.0.tier": "does not name a tier in this request"},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, fields := planTiers(tt.in)
			assert.Equal(t, tt.want, fields)
		})
	}
}

func TestPlanTiers_SortOrderIsRequestOrderAndNamesAreTrimmed(t *testing.T) {
	a := uuid.New()
	plan, fields := planTiers(TiersInput{
		Tiers:    []TierInput{{Name: " Floor ", PricePaise: 300, Color: "#111111"}, {Name: "Balcony", PricePaise: 100, Color: "#222222"}},
		Sections: []SectionInput{{a, "BALCONY"}},
	})
	assert.Empty(t, fields)
	assert.Equal(t, []string{"Floor", "Balcony"}, plan.names)
	assert.Equal(t, []int32{0, 1}, plan.sortOrders)
	assert.Equal(t, []int64{300, 100}, plan.prices)
	assert.Equal(t, []string{"balcony"}, plan.sectionTier)
}

func TestEscapeLike(t *testing.T) {
	assert.Equal(t, `100\% fun`, escapeLike("100% fun"))
	assert.Equal(t, `a\_b`, escapeLike("a_b"))
	assert.Equal(t, `back\\slash`, escapeLike(`back\slash`))
	assert.Equal(t, "plain words", escapeLike("plain words"))
}

func TestEventChanges_OnlyAdmission(t *testing.T) {
	rate, title := 50, "New"
	assert.True(t, EventChanges{}.onlyAdmission())
	assert.True(t, EventChanges{AdmissionRate: &rate, AdmissionCap: &rate}.onlyAdmission())
	assert.False(t, EventChanges{AdmissionRate: &rate, Title: &title}.onlyAdmission())
}
