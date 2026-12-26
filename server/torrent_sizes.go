package server

import (
	"fmt"
	"log"

	"github.com/gorilla/websocket"
	"github.com/volatiletech/null/v8"

	"go-poc/db"
	"go-poc/torrents/tpb"
)

// searchSizes asks apibay for torrent sizes; tests replace it.
var searchSizes = tpb.SearchSizes

// GetTorrentSizes answers with the sizes of the torrents of a movie, or of an
// episode when the request has an episodeId, by torrent id.
func (s *Server) GetTorrentSizes(c *websocket.Conn, req PayloadRequest) {
	metaDataId, _ := titleField("metaDataId")(req) // onTitle has made sure of it
	episodeId, isEpisode := titleField("episodeId")(req)
	sizes, err := torrentSizes(metaDataId, null.NewInt64(episodeId, isEpisode))
	if err != nil {
		transmitPromiseReject(c, req, fmt.Sprintf("could not get the torrent sizes: %s", err))
		return
	}
	transmitPromiseResponse(c, req, sizes)
}

// torrentSizes returns the sizes of a movie's or an episode's torrents by id. It
// looks up the ones saved without a size on apibay and saves those it finds. The
// others are left out and looked up again at the next request: a search can fail,
// and apibay now and then wrongly answers that it has nothing.
func torrentSizes(metaDataId int64, episodeId null.Int64) (map[int64]int64, error) {
	rows, err := db.DB.Query(`SELECT t.id, UPPER(t.infoHash), t.size, t.raw, t.title, t.year, e.season, e.episode
		FROM torrentFile t LEFT JOIN episode e ON e.id = t.episodeId
		WHERE t.metaDataId = ? AND t.episodeId IS ?`, metaDataId, episodeId)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	sizes := map[int64]int64{}
	missing := map[int64]string{} // info hash by torrent id
	searches := map[string]bool{}
	for rows.Next() {
		var id int64
		var hash, raw, title null.String
		var size, year, season, episode null.Int64
		if err := rows.Scan(&id, &hash, &size, &raw, &title, &year, &season, &episode); err != nil {
			return nil, err
		}
		if size.Valid {
			sizes[id] = size.Int64
			continue
		}
		missing[id] = hash.String
		// The episode or movie the torrent is of, so that one search finds the
		// others of it as well. A title alone would find too much else.
		search := raw.String
		if title.String != "" && episode.Valid {
			search = fmt.Sprintf("%s S%02dE%02d", title.String, season.Int64, episode.Int64)
		} else if title.String != "" && year.Int64 > 0 {
			search = fmt.Sprintf("%s %d", title.String, year.Int64)
		}
		searches[search] = true
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}

	for search := range searches {
		found, err := searchSizes(search) // by info hash
		if err != nil {
			log.Printf("could not search apibay for the sizes of %q: %v", search, err)
			continue
		}
		for id, hash := range missing {
			size, ok := found[hash]
			if !ok {
				continue
			}
			sizes[id] = size
			if _, err := db.DB.Exec(`UPDATE torrentFile SET size = ? WHERE id = ?`, size, id); err != nil {
				log.Printf("could not save the size of torrent id=%d: %v", id, err)
			}
		}
	}
	return sizes, nil
}
