package db

import "testing"

func TestTitlesWithoutImdbIdCanBeSavedAfterTheMigration(t *testing.T) {
	conn := memDB(t)
	if _, err := conn.Exec(metaDataTableSQL("metaData") + `;
		INSERT INTO metaData (title, imdbId) VALUES ('first without', ''), ('with', 'tt1');`); err != nil {
		t.Fatal(err)
	}
	// what the sweeps ran into: a second title without an IMDb id
	if _, err := conn.Exec(`INSERT INTO metaData (title, imdbId) VALUES ('second without', '')`); err == nil {
		t.Fatal(`a second "" IMDb id was saved; the unique constraint this migration works around is gone`)
	}

	for i := 0; i < 2; i++ { // safe to run again
		if err := MigrateEmptyImdbIdToNull(conn); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := conn.Exec(`INSERT INTO metaData (title, imdbId) VALUES ('second without', NULL), ('third without', NULL)`); err != nil {
		t.Fatalf("titles without an IMDb id could not be saved: %v", err)
	}
	var empty, kept int
	if err := conn.QueryRow(`SELECT count(*) FILTER (WHERE imdbId = ''), count(*) FILTER (WHERE imdbId = 'tt1') FROM metaData`).Scan(&empty, &kept); err != nil {
		t.Fatal(err)
	}
	if empty != 0 || kept != 1 {
		t.Errorf(`%d titles still have "" and %d kept tt1, want 0 and 1`, empty, kept)
	}
}
