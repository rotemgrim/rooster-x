package server

import (
	"database/sql"
	"errors"
	"maps"
	"slices"
	"testing"

	"github.com/volatiletech/null/v8"

	"go-poc/db"
)

func TestTorrentSizes(t *testing.T) {
	mem, err := sql.Open("sqlite", ":memory:")
	if err != nil {
		t.Fatal(err)
	}
	mem.SetMaxOpenConns(1) // every connection would get its own :memory: database
	if _, err := mem.Exec(`CREATE TABLE episode (id INTEGER PRIMARY KEY, season INTEGER, episode INTEGER);
		INSERT INTO episode VALUES (7, 2, 7), (8, 2, 8);
		CREATE TABLE torrentFile (id INTEGER PRIMARY KEY, metaDataId INTEGER, episodeId INTEGER,
			raw TEXT, title TEXT, year INTEGER, infoHash TEXT COLLATE NOCASE, size INTEGER);
		INSERT INTO torrentFile VALUES
			(1, 1, 8, 'Fallout.2024.S02E08.1080p.WEB.h264-ETHEL', 'Fallout', 2024, 'aa', NULL),
			(2, 1, 8, 'Fallout S02E08 720p WEB H264-SYLiX', 'Fallout', 0, 'BB', NULL),
			(3, 1, 8, 'Fallout.S02E08.2160p.WEB.h265-GONE', 'Fallout', 0, 'CC', NULL),
			(4, 1, 7, 'Fallout.S02E07.1080p.WEB.h264-ETHEL', 'Fallout', 0, 'DD', NULL),
			(5, 2, NULL, 'Prey.2022.1080p.WEB-DL.H.264-CMRG', 'Prey', 2022, 'EE', 7),
			(6, 2, NULL, 'Prey.2022.2160p.WEB-DL.H.265-CMRG', 'Prey', 2022, 'FF', NULL),
			(7, 2, NULL, 'Predator.Prey.2022.720p.WEB-DL.H.265-CMRG', 'Predator Prey', 2022, 'AB', NULL),
			(8, 2, NULL, 'Prey.1080p.WEB-DL.H.264-CMRG', 'Prey', 0, 'AC', NULL)`); err != nil {
		t.Fatal(err)
	}
	var searches []string
	failing := "" // the search that fails
	prevDB, prevSearch := db.DB, searchSizes
	db.DB = mem
	searchSizes = func(query string) (map[string]int64, error) {
		searches = append(searches, query)
		if query == failing {
			return nil, errors.New("apibay is down")
		}
		return map[string]map[string]int64{
			"Fallout S02E08":               {"AA": 100, "BB": 200, "DD": 999},
			"Prey 2022":                    {"EE": 8, "FF": 300},
			"Predator Prey 2022":           {"AB": 400},
			"Prey.1080p.WEB-DL.H.264-CMRG": {"AC": 500},
		}[query], nil
	}
	t.Cleanup(func() {
		db.DB, searchSizes = prevDB, prevSearch
		mem.Close()
	})

	check := func(metaDataId int64, episodeId null.Int64, want map[int64]int64, wantSearches ...string) {
		t.Helper()
		searches = nil
		sizes, err := torrentSizes(metaDataId, episodeId)
		if err != nil {
			t.Fatal(err)
		}
		if !maps.Equal(sizes, want) {
			t.Errorf("sizes = %v, want %v", sizes, want)
		}
		slices.Sort(searches)
		if !slices.Equal(searches, wantSearches) {
			t.Errorf("searched %q, want %q", searches, wantSearches)
		}
	}

	episode := map[int64]int64{1: 100, 2: 200}
	check(1, null.Int64From(8), episode, "Fallout S02E08")
	check(1, null.Int64From(8), episode, "Fallout S02E08") // still looking for the third

	// what the other searches find is kept when one fails, which is tried again
	const noYear = "Prey.1080p.WEB-DL.H.264-CMRG"
	failing = "Predator Prey 2022"
	check(2, null.Int64{}, map[int64]int64{5: 7, 6: 300, 8: 500}, "Predator Prey 2022", "Prey 2022", noYear)
	failing = ""
	movie := map[int64]int64{5: 7, 6: 300, 7: 400, 8: 500}
	check(2, null.Int64{}, movie, "Predator Prey 2022")
	check(2, null.Int64{}, movie) // all saved
}
