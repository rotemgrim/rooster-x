package gtmdb

import (
	"context"
	"go-poc/db"
	m "go-poc/models"
	"go-poc/ptnutil"
	"log"

	"github.com/volatiletech/null/v8"
	"github.com/volatiletech/sqlboiler/v4/queries/qm"
)

// parsedName is what the names of a file and a torrent of the same movie or
// series have in common: the title the name parser reads from them, down to its
// letters and digits, and the year.
type parsedName struct {
	title  string
	year   int
	series bool
}

// LinkFilesByTorrent links the library files without a title to the title (and
// episode) of the torrents with the same parsed name, and returns how many it
// linked. It finds titles that a search on TMDB by that name does not, as a
// torrent may have been linked through its IMDb id or by hand. It reads only the
// database, so every sweep can try the files TMDB had nothing for again.
func LinkFilesByTorrent() (linked int) {
	ctx := context.Background()
	files, err := m.MediaFiles(qm.Where(`metaDataId IS NULL`)).All(ctx, db.DB)
	if err != nil {
		log.Printf("could not load the files without a title: %v", err)
		return 0
	}
	if len(files) == 0 {
		return 0
	}
	titles, err := torrentTitles()
	if err != nil {
		log.Printf("could not load the titles of the torrents: %v", err)
		return 0
	}

	for _, file := range files {
		tor, err := ptnutil.SafeParse(file.Raw.String)
		if err != nil {
			continue
		}
		series := ptnutil.IsEpisode(*tor)
		title := titles[parsedName{normalizeTitle(tor.Title), tor.Year, series}]
		if title == 0 {
			continue
		}
		var episodeId null.Int64
		if series {
			episode, err := m.Episodes(
				qm.Where("metaDataId = ?", title),
				qm.Where("season = ?", tor.Season),
				qm.Where("episode = ?", tor.Episode),
			).One(ctx, db.DB)
			if err != nil {
				continue // not in the database
			}
			episodeId = episode.ID
		}
		if err := saveFileMatch(file, null.Int64From(title), episodeId); err != nil {
			log.Printf("could not link %s to title %d: %v", file.Raw.String, title, err)
			continue
		}
		linked++
	}
	return linked
}

// torrentTitles returns the title (metaDataId) the torrents of each parsed name
// are linked to, or 0 for a name whose torrents are on different titles.
func torrentTitles() (map[parsedName]int64, error) {
	rows, err := db.DB.Query(`
		SELECT DISTINCT t.title, IFNULL(t.year, 0), IFNULL(md.series, 0), md.id
		FROM torrentFile t JOIN metaData md ON md.id = t.metaDataId
		WHERE t.title IS NOT NULL`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	titles := map[parsedName]int64{}
	for rows.Next() {
		var name parsedName
		var metaDataId int64
		if err := rows.Scan(&name.title, &name.year, &name.series, &metaDataId); err != nil {
			return nil, err
		}
		if name.title = normalizeTitle(name.title); name.title == "" {
			continue
		}
		if other, ok := titles[name]; ok && other != metaDataId {
			metaDataId = 0
		}
		titles[name] = metaDataId
	}
	return titles, rows.Err()
}
