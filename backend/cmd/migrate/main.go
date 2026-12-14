// Command migrate applies or rolls back database migrations, using the SQL
// files embedded from backend/db/migrations. It reads DATABASE_URL.
//
//	migrate up            apply every pending migration
//	migrate down [N]      roll back N migrations (default 1)
//	migrate version       print the applied version
//	migrate force V       mark version V as applied without running anything
//	                      (only to repair a "dirty" state)
//
// The api and worker never migrate on startup: migrations run as a separate,
// deliberate step (docs/spec.md section 6.9).
package main

import (
	"errors"
	"fmt"
	"os"
	"strconv"

	"github.com/shauryagupta3/TicketRush/backend/db/migrations"
)

const usage = "usage: migrate up | down [N] | version | force VERSION"

func main() {
	if err := run(os.Args[1:], os.Getenv("DATABASE_URL")); err != nil {
		fmt.Fprintln(os.Stderr, "migrate:", err)
		os.Exit(1)
	}
}

func run(args []string, databaseURL string) error {
	if len(args) == 0 {
		return errors.New(usage)
	}
	if databaseURL == "" {
		return errors.New("DATABASE_URL is not set")
	}

	switch args[0] {
	case "up":
		if err := migrations.Up(databaseURL); err != nil {
			return err
		}
	case "down":
		steps := 1
		if len(args) > 1 {
			n, err := strconv.Atoi(args[1])
			if err != nil {
				return fmt.Errorf("down: %q is not a number", args[1])
			}
			steps = n
		}
		if err := migrations.Down(databaseURL, steps); err != nil {
			return err
		}
	case "force":
		if len(args) < 2 {
			return errors.New("force: missing version")
		}
		v, err := strconv.Atoi(args[1])
		if err != nil {
			return fmt.Errorf("force: %q is not a number", args[1])
		}
		if err := migrations.Force(databaseURL, v); err != nil {
			return err
		}
	case "version":
	default:
		return errors.New(usage)
	}

	version, dirty, err := migrations.Version(databaseURL)
	if err != nil {
		return err
	}
	state := "clean"
	if dirty {
		state = "DIRTY: the last migration failed halfway; fix it, then use force"
	}
	fmt.Printf("database at version %d (%s)\n", version, state)
	return nil
}
