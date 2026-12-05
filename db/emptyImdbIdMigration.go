package db

import (
	"database/sql"
	"fmt"
	"log"
)

// MigrateEmptyImdbIdToNull saves "no IMDb id" as NULL instead of "". imdbId is
// unique, and SQLite lets many rows be NULL but only one be "", so once a title
// without an IMDb id was saved, every other one failed to insert, and the
// torrents and files of those titles were looked up on TMDB again at every sweep.
//
// Safe to run multiple times.
func MigrateEmptyImdbIdToNull(db *sql.DB) error {
	res, err := db.Exec(`UPDATE metaData SET imdbId = NULL WHERE imdbId = ''`)
	if err != nil {
		return fmt.Errorf("could not clear empty IMDb ids: %w", err)
	}
	if n, _ := res.RowsAffected(); n > 0 {
		log.Printf("✓ Cleared %d empty IMDb ids on metaData", n)
	}
	return nil
}
