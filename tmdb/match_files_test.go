package gtmdb

import (
	"database/sql"
	"errors"
	"fmt"
	"go-poc/db"
	m "go-poc/models"
	"net/http"
	"net/http/httptest"
	"testing"

	tmdb "github.com/cyruzin/golang-tmdb"
	ptn "github.com/middelink/go-parse-torrent-name"
	"github.com/volatiletech/null/v8"
	"github.com/volatiletech/sqlboiler/v4/queries/qm"
	_ "modernc.org/sqlite"
)

func TestIsNoMatch(t *testing.T) {
	cases := []struct {
		name string
		err  error
		want bool
	}{
		{"no title on TMDB", noMatchError{errors.New("no movie found for x")}, true},
		{"TMDB has no such episode", fmt.Errorf("TMDB has no S01E09 of x: %w", tmdb.Error{StatusCode: tmdbResourceNotFound}), true},
		{"TMDB rate limit", tmdb.Error{StatusCode: 25}, false},
		{"request failed", errors.New("dial tcp: no such host"), false},
	}
	for _, c := range cases {
		if got := isNoMatch(c.err); got != c.want {
			t.Errorf("%s: isNoMatch = %v, want %v", c.name, got, c.want)
		}
	}
}

// A failed match is saved on the row despite the foreign key on metaDataId,
// and only the rows TMDB has nothing for are left out of the next sweep.
func TestFailedMatchIsSavedAndSkipped(t *testing.T) {
	conn, err := sql.Open("sqlite", "file::memory:?_pragma=foreign_keys(1)")
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	conn.SetMaxOpenConns(1)
	for _, table := range []string{"torrentFile", "mediaFile"} {
		if _, err := conn.Exec(`CREATE TABLE IF NOT EXISTS metaData (id INTEGER PRIMARY KEY);
			CREATE TABLE ` + table + ` (id INTEGER PRIMARY KEY, metaDataId INTEGER, status VARCHAR(10) DEFAULT 'not-scanned',
				scanError TEXT, FOREIGN KEY (metaDataId) REFERENCES metaData(id));
			INSERT INTO ` + table + ` (id) VALUES (1), (2), (3)`); err != nil {
			t.Fatal(err)
		}
	}
	// the old way of marking a failure, which the foreign key turns down
	if _, err := conn.Exec(`UPDATE torrentFile SET metaDataId = 0 WHERE id = 3`); err == nil {
		t.Fatal("foreign keys are not enforced, so this test proves nothing")
	}
	old := db.DB
	db.DB = conn
	defer func() { db.DB = old }()

	noMatch := noMatchError{errors.New("no movie found for x")}
	offline := errors.New("dial tcp: no such host")
	for _, table := range []string{"torrentFile", "mediaFile"} {
		saveMatchFailure(table, 1, noMatch)
		saveMatchFailure(table, 2, offline)
	}

	for _, table := range []string{"torrentFile", "mediaFile"} {
		want := map[int64]string{1: statusUnmatched, 2: statusError, 3: "not-scanned"}
		rows, err := conn.Query(`SELECT id, status, metaDataId IS NULL, scanError IS NOT NULL FROM ` + table)
		if err != nil {
			t.Fatal(err)
		}
		for rows.Next() {
			var id int64
			var status string
			var unlinked, hasError bool
			if err := rows.Scan(&id, &status, &unlinked, &hasError); err != nil {
				t.Fatal(err)
			}
			if status != want[id] || !unlinked || hasError != (id != 3) {
				t.Errorf("%s %d: status %q, unlinked %v, error saved %v; want %q, unlinked, error saved %v",
					table, id, status, unlinked, hasError, want[id], id != 3)
			}
		}
		rows.Close()
	}

	// what the torrent and library sweeps match
	torrents, err := m.TorrentFiles(NeedsMatch).Count(t.Context(), conn)
	if err != nil || torrents != 2 {
		t.Errorf("torrent sweep picks %d torrents (%v), want 2", torrents, err)
	}
	files, err := m.MediaFiles(NeedsMatch).Count(t.Context(), conn)
	if err != nil || files != 2 {
		t.Errorf("library sweep picks %d files (%v), want 2", files, err)
	}
}

// A series is saved only once TMDB has the episode, for library files and
// torrents alike, so an episode TMDB does not know leaves no empty series.
func TestMatchNameSavesNoSeriesWithoutItsEpisode(t *testing.T) {
	t.Chdir(t.TempDir())
	old := db.DB
	db.Init()
	t.Cleanup(func() { db.DB.Close(); db.DB = old })

	// TMDB answers that it does not have the episode
	fake := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusNotFound)
		fmt.Fprint(w, `{"status_code":34,"status_message":"The resource you requested could not be found."}`)
	}))
	defer fake.Close()
	client, err := tmdb.Init("test")
	if err != nil {
		t.Fatal(err)
	}
	client.SetCustomBaseURL(fake.URL)
	defer client.SetCustomBaseURL("https://api.themoviedb.org/3")

	series := func(ptn.TorrentInfo) (*m.MetaDatum, []string, error) {
		return &m.MetaDatum{Title: null.StringFrom("Some Show"), TMDBID: null.Int64From(4242), Series: null.BoolFrom(true)}, nil, nil
	}
	_, _, err = matchName(client, "Some.Show.S01E99.1080p.WEB.x264", series, func(string) {})
	if !isNoMatch(err) {
		t.Fatalf("matchName error = %v, want TMDB's not found", err)
	}
	if n, err := m.MetaData(qm.Where("tmdbId = ?", 4242)).Count(t.Context(), db.DB); err != nil || n != 0 {
		t.Errorf("%d series saved (%v), want none", n, err)
	}
}
