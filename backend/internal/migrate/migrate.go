package migrate

import (
	"errors"
	"fmt"
	"github.com/golang-migrate/migrate/v4"
	_ "github.com/golang-migrate/migrate/v4/database/postgres"
	_ "github.com/golang-migrate/migrate/v4/source/file"
)

// Up applies all pending migrations.
// migrationsURL is typically "file:///absolute/path/to/migrations" or "file://./migrations" (cwd-dependent).
func Up(databaseURL, migrationsURL string) (err error) {
	m, err := migrate.New(migrationsURL, databaseURL)
	if err != nil {
		return fmt.Errorf("migrate new: %w", err)
	}
	defer func() {
		sourceErr, dbErr := m.Close()
		if err != nil {
			return
		}
		if sourceErr != nil {
			err = fmt.Errorf("migrate close source: %w", sourceErr)
			return
		}
		if dbErr != nil {
			err = fmt.Errorf("migrate close database: %w", dbErr)
		}
	}()
	if err := m.Up(); err != nil && !errors.Is(err, migrate.ErrNoChange) {
		return fmt.Errorf("migrate up: %w", err)
	}
	return nil
}
