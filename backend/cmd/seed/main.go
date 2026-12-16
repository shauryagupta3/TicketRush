// Command seed fills a migrated database with demo data (docs/spec.md 6.9).
//
//	seed demo   an admin, an organizer, five customers, "Demo Arena"
//	            (2,000 seats), "Mega Stadium" (20,000 seats) and five
//	            events by the organizer (events.go)
//
// It is idempotent: users that exist (by email), venues that exist (by
// name) and events that exist (by title, among the organizer's) are
// skipped, so running it twice changes nothing. Everything is created
// through the auth, venues and events services, so seeded data passes the
// same rules as data created through the API. Event dates are relative to
// the first run; reset the database (task reset) to move them forward.
//
// Settings come from the environment like the api's (DATABASE_URL,
// JWT_SECRET, ...); SEED_PASSWORD sets every seeded user's password
// (default ticketrush-demo-password). Do not run two seeds at once: venue
// names are not unique in the database, so both could create a venue.
package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"os"
	"os/signal"
	"runtime"
	"syscall"
	"time"

	"github.com/google/uuid"

	"github.com/shauryagupta3/TicketRush/backend/internal/auth"
	"github.com/shauryagupta3/TicketRush/backend/internal/events"
	"github.com/shauryagupta3/TicketRush/backend/internal/inventory"
	"github.com/shauryagupta3/TicketRush/backend/internal/platform/config"
	"github.com/shauryagupta3/TicketRush/backend/internal/platform/db"
	"github.com/shauryagupta3/TicketRush/backend/internal/platform/identity"
	"github.com/shauryagupta3/TicketRush/backend/internal/platform/logging"
	"github.com/shauryagupta3/TicketRush/backend/internal/venues"
)

const (
	usage = "usage: seed demo"
	// defaultPassword is public (it is in the docs): demo data only.
	defaultPassword = "ticketrush-demo-password"
	adminEmail      = "admin@ticketrush.test"
	organizerEmail  = "organizer@ticketrush.test"
)

// demoUser is one account the demo seed creates.
type demoUser struct {
	email string
	role  identity.Role
}

func demoUsers() []demoUser {
	users := []demoUser{
		{adminEmail, identity.RoleAdmin},
		{organizerEmail, identity.RoleOrganizer},
	}
	for i := 1; i <= 5; i++ {
		users = append(users, demoUser{fmt.Sprintf("customer%d@ticketrush.test", i), identity.RoleCustomer})
	}
	return users
}

func main() {
	if err := runFromEnv(); err != nil {
		fmt.Fprintln(os.Stderr, "seed:", err)
		os.Exit(1)
	}
}

// runFromEnv reads the settings from the environment and runs the command
// named by the arguments.
func runFromEnv() error {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	cfg, err := config.Load()
	if err != nil {
		return fmt.Errorf("invalid configuration:\n%w", err)
	}
	password := os.Getenv("SEED_PASSWORD")
	if password == "" {
		password = defaultPassword
	}
	logger := logging.New(os.Stderr, cfg.Log.Level, cfg.Log.Format)
	return run(ctx, os.Args[1:], cfg, password, logger, os.Stdout)
}

// run executes one seed command, printing what it did to out.
func run(ctx context.Context, args []string, cfg config.Config, password string, logger *slog.Logger, out io.Writer) error {
	if len(args) != 1 || args[0] != "demo" {
		return errors.New(usage)
	}
	database, err := db.Open(ctx, cfg.DB, "ticketrush-seed")
	if err != nil {
		return err
	}
	defer database.Close()

	s := seeder{
		auth: auth.NewService(database,
			auth.NewHasher(auth.DefaultPasswordParams, runtime.GOMAXPROCS(0), time.Minute),
			auth.NewTokenIssuer(cfg.Auth.JWTSecret, cfg.Auth.AccessTokenTTL, time.Now),
			cfg.Auth, logger),
		venues:  venues.NewService(database, logger),
		events:  events.NewService(database, inventory.NewService(database), logger),
		publish: events.NewPublishService(database, logger),
		out:     out,
	}
	return s.demo(ctx, password)
}

type seeder struct {
	auth    *auth.Service
	venues  *venues.Service
	events  *events.Service
	publish *events.PublishService
	out     io.Writer
}

func (s seeder) printf(format string, args ...any) {
	_, _ = fmt.Fprintf(s.out, format+"\n", args...)
}

// demo creates the demo users, venues and events that do not exist yet.
func (s seeder) demo(ctx context.Context, password string) error {
	var admin, organizer auth.User
	for _, du := range demoUsers() {
		u, created, err := s.ensureUser(ctx, du, password)
		if err != nil {
			return err
		}
		switch {
		case created:
			s.printf("user %-28s %-9s created", u.Email, u.Role)
		case u.Role != du.role:
			s.printf("user %-28s %-9s exists with another role (wanted %s), left unchanged", u.Email, u.Role, du.role)
		default:
			s.printf("user %-28s %-9s exists, skipped", u.Email, u.Role)
		}
		switch du.email {
		case adminEmail:
			admin = u
		case organizerEmail:
			organizer = u
		}
	}
	// Venues are imported as the admin, through the same role check and
	// validation as POST /org/venues. Acting as admin is only honest if the
	// account really is one.
	if admin.Role != identity.RoleAdmin {
		return fmt.Errorf("%s has role %s, not admin; fix it or reset the database (task reset)", adminEmail, admin.Role)
	}
	actx := identity.With(ctx, identity.Principal{UserID: admin.ID, Role: identity.RoleAdmin})

	existing, err := s.venues.List(actx)
	if err != nil {
		return fmt.Errorf("list venues: %w", err)
	}
	venueIDs := make(map[string]uuid.UUID, len(existing))
	for _, v := range existing {
		venueIDs[v.Name] = v.ID
	}
	for _, layout := range []venues.NewVenue{demoArena(), megaStadium()} {
		if _, ok := venueIDs[layout.Name]; ok {
			s.printf("venue %-27q exists, skipped", layout.Name)
			continue
		}
		start := time.Now()
		v, err := s.venues.Import(actx, layout)
		if err != nil {
			return fmt.Errorf("import venue %q: %w", layout.Name, err)
		}
		s.printf("venue %-27q created: %d seats in %d sections, %dx%d, in %s",
			v.Name, v.SeatCount, len(v.Sections), v.Width, v.Height, time.Since(start).Round(time.Millisecond))
		venueIDs[v.Name] = v.ID
	}

	// Events belong to the organizer, so they are created as the organizer.
	if organizer.Role != identity.RoleOrganizer {
		return fmt.Errorf("%s has role %s, not organizer; fix it or reset the database (task reset)", organizerEmail, organizer.Role)
	}
	octx := identity.With(ctx, identity.Principal{UserID: organizer.ID, Role: identity.RoleOrganizer})
	return s.seedEvents(octx, venueIDs)
}

// ensureUser returns the account with du's email, creating it if missing.
func (s seeder) ensureUser(ctx context.Context, du demoUser, password string) (auth.User, bool, error) {
	u, err := s.auth.UserByEmail(ctx, du.email)
	if err == nil {
		return u, false, nil
	}
	if !errors.Is(err, auth.ErrUserNotFound) {
		return auth.User{}, false, err
	}
	u, err = s.auth.CreateUser(ctx, du.email, password, du.role)
	if errors.Is(err, auth.ErrEmailTaken) {
		// Created by someone else since the lookup.
		u, err = s.auth.UserByEmail(ctx, du.email)
		return u, false, err
	}
	if err != nil {
		return auth.User{}, false, fmt.Errorf("create %s: %w", du.email, err)
	}
	return u, true, nil
}
