package gtmdb

import (
	"go-poc/db"
	"testing"
)

func TestLinkFilesByTorrent(t *testing.T) {
	t.Chdir(t.TempDir())
	old := db.DB
	db.Init()
	t.Cleanup(func() { db.DB.Close(); db.DB = old })
	exec := func(query string, args ...any) {
		t.Helper()
		if _, err := db.DB.Exec(query, args...); err != nil {
			t.Fatal(err)
		}
	}

	exec(`INSERT INTO metaData (id, title, year, series) VALUES
		(1, 'Universal Soldier', 1992, 0), (2, 'Agents of SHIELD', 2013, 1), (3, 'Twin A', 2020, 0), (4, 'Twin B', 2020, 0)`)
	exec(`INSERT INTO episode (id, metaDataId, season, episode) VALUES (20, 2, 1, 2)`)
	exec(`INSERT INTO torrentFile (magnet, title, year, metaDataId) VALUES
		('a', 'Universal Soldier Uncut', 1992, 1),
		('b', 'Marvel''s Agents of S.H.I.E.L.D.', 0, 2),
		('c', 'Twins Uncut', 2020, 3), ('d', 'Twins Uncut', 2020, 4),
		('e', 'Linked Later', 2020, NULL)`)

	// what a file is linked to, 0 for nothing
	type link struct{ title, episode int64 }
	none := link{}
	files := []struct {
		why, raw   string
		now, later link // after the first sweep, and after the second
	}{
		{"the torrent's own file", "Universal Soldier Uncut 1992- 2160p AIUP.Bluray.60FPS.H265.SDR.EngSubs_Marjenbo .mkv", link{1, 0}, link{1, 0}},
		{"another release", "universal.soldier.uncut.1992.1080p.bluray.x264-GRP.mkv", link{1, 0}, link{1, 0}},
		{"another year", "Universal.Soldier.Uncut.1999.1080p.BluRay.x264-GRP.mkv", none, none},
		{"an episode", "Marvels.Agents.of.SHIELD.S01E02.1080p.WEB.x264-GRP.mkv", link{2, 20}, link{2, 20}},
		{"an episode saved later", "Marvels.Agents.of.SHIELD.S01E99.1080p.WEB.x264-GRP.mkv", none, link{2, 99}},
		{"a movie named like the series", "Marvels.Agents.of.SHIELD.1080p.WEB.x264-GRP.mkv", none, none},
		{"torrents on different titles", "Twins.Uncut.2020.1080p.BluRay.x264-GRP.mkv", none, none},
		{"a torrent linked later", "Linked.Later.2020.1080p.BluRay.x264-GRP.mkv", none, link{3, 0}},
	}
	for i, f := range files {
		exec(`INSERT INTO mediaFile (id, raw, path, status, scanError) VALUES (?, ?, ?, ?, 'no movie found')`, i+1, f.raw, f.raw, statusUnmatched)
	}
	check := func(why string, id int, want link) {
		t.Helper()
		var got link
		var status string
		var hasError bool
		if err := db.DB.QueryRow(`SELECT IFNULL(metaDataId, 0), IFNULL(episodeId, 0), status, scanError IS NOT NULL
			FROM mediaFile WHERE id = ?`, id).Scan(&got.title, &got.episode, &status, &hasError); err != nil {
			t.Fatal(err)
		}
		if unlinked := want == none; got != want || (status == statusUnmatched) != unlinked || hasError != unlinked {
			t.Errorf("%s: linked to %+v, status %q, has error %v; want %+v", why, got, status, hasError, want)
		}
	}

	if n := LinkFilesByTorrent(); n != 3 {
		t.Errorf("linked %d files, want 3", n)
	}
	for i, f := range files {
		check(f.why, i+1, f.now)
	}

	exec(`UPDATE torrentFile SET metaDataId = 3 WHERE magnet = 'e'`)
	exec(`INSERT INTO episode (id, metaDataId, season, episode) VALUES (99, 2, 1, 99)`)
	if n := LinkFilesByTorrent(); n != 2 {
		t.Errorf("linked %d more files, want 2", n)
	}
	for i, f := range files {
		check(f.why, i+1, f.later)
	}
}
