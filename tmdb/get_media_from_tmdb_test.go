package gtmdb

import (
	"testing"

	tmdb "github.com/cyruzin/golang-tmdb"
)

// imdbId is unique, so a title TMDB knows no IMDb id for must save NULL, not ""
func TestTitleWithoutImdbIdHasNoImdbId(t *testing.T) {
	details := func(imdbId string) *tmdb.TVDetails {
		// what GetTVDetails appends with external_ids, credits and content_ratings
		return &tmdb.TVDetails{
			Name:                   "x",
			TVExternalIDsAppend:    &tmdb.TVExternalIDsAppend{TVExternalIDs: &tmdb.TVExternalIDs{IMDbID: imdbId}},
			TVCreditsAppend:        &tmdb.TVCreditsAppend{},
			TVContentRatingsAppend: &tmdb.TVContentRatingsAppend{},
		}
	}
	md, _, err := buildSeriesMetaData(details(""))
	if err != nil {
		t.Fatal(err)
	}
	if md.ImdbId.Valid {
		t.Errorf("series without an IMDb id saves imdbId %q, want NULL", md.ImdbId.String)
	}
	md, _, err = buildSeriesMetaData(details("tt1"))
	if err != nil || md.ImdbId.String != "tt1" {
		t.Errorf("series with IMDb id tt1 saves imdbId %q (err %v)", md.ImdbId.String, err)
	}
}
