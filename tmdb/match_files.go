package gtmdb

import (
	"context"
	"errors"
	"fmt"
	"go-poc/db"
	m "go-poc/models"
	"go-poc/ptnutil"
	"log"

	tmdb "github.com/cyruzin/golang-tmdb"
	ptn "github.com/middelink/go-parse-torrent-name"
	"github.com/volatiletech/null/v8"
	"github.com/volatiletech/sqlboiler/v4/boil"
	"github.com/volatiletech/sqlboiler/v4/queries/qm"
)

// The status of a library file or torrent after a sweep has tried to match it.
const (
	statusScanned   = "scanned"   // linked to its TMDB title
	statusError     = "error"     // matching failed in a way the next sweep may get past
	statusUnmatched = "unmatched" // TMDB has nothing for it, so the sweeps don't ask again
)

// tmdbResourceNotFound is TMDB's status code for a title or episode it does not have.
const tmdbResourceNotFound = 34

// NeedsMatch selects the library files or torrents a sweep looks up on TMDB:
// those with no title, apart from the ones TMDB had nothing for.
var NeedsMatch = qm.Where(`metaDataId IS NULL AND status IS NOT ?`, statusUnmatched)

// SweepProgress returns what a sweep matching item i of total tells the user
// while it matches, through broadcast.
func SweepProgress(broadcast func(string), i, total int) func(string) {
	return func(what string) {
		broadcast(fmt.Sprintf("Getting TMDB data [%d/%d] for %s", i, total, what))
	}
}

// MatchMediaFile links a library file to its TMDB title (and episode) for a
// sweep and, when that fails, saves why on the file.
func MatchMediaFile(file *m.MediaFile, client *tmdb.Client, say func(string)) error {
	find := func(tor ptn.TorrentInfo) (*m.MetaDatum, []string, error) {
		return GetMediaFromTMDB(client, tor)
	}
	metaDataId, episodeId, err := matchName(client, file.Raw.String, find, say)
	if err == nil {
		err = saveFileMatch(file, metaDataId, episodeId)
	}
	if err != nil {
		saveMatchFailure("mediaFile", file.ID.Int64, err)
	}
	return err
}

// saveFileMatch saves the title (and episode) a library file is of.
func saveFileMatch(file *m.MediaFile, metaDataId, episodeId null.Int64) error {
	file.MetaDataId, file.EpisodeId = metaDataId, episodeId
	file.Status, file.ScanError = null.StringFrom(statusScanned), null.String{}
	_, err := file.Update(context.Background(), db.DB, boil.Infer())
	return err
}

// MatchTorrent links a torrent to its TMDB title (and episode) for a sweep and,
// when that fails, saves why on the torrent. It finds the title through the IMDb
// id apibay gave the torrent, or by searching for its name when there is none.
func MatchTorrent(file *m.TorrentFile, client *tmdb.Client, say func(string)) error {
	find := func(tor ptn.TorrentInfo) (*m.MetaDatum, []string, error) {
		// imdbId comes from apibay; the sqlboiler model predates the column
		var imdbId null.String
		_ = db.DB.QueryRow(`SELECT imdbId FROM torrentFile WHERE id = ?`, file.ID).Scan(&imdbId)
		return GetMediaFromTMDBWithImdb(client, tor, imdbId.String, 0)
	}
	err := linkTorrent(file, client, find, say)
	if err != nil {
		saveMatchFailure("torrentFile", file.ID.Int64, err)
	}
	return err
}

// linkTorrent links a torrent to the TMDB title (and episode) find gives it.
// When it fails, the torrent is left as it was.
func linkTorrent(file *m.TorrentFile, client *tmdb.Client, find titleFinder, say func(string)) error {
	metaDataId, episodeId, err := matchName(client, file.Raw.String, find, say)
	if err != nil {
		return err
	}
	file.MetaDataId, file.EpisodeId, file.Status = metaDataId, episodeId, null.StringFrom(statusScanned)
	_, err = file.Update(context.Background(), db.DB, boil.Infer())
	return err
}

// titleFinder looks up on TMDB the title of a parsed name, with its genres.
type titleFinder func(ptn.TorrentInfo) (*m.MetaDatum, []string, error)

// matchName finds the TMDB title (and, for an episode, the episode) of a file
// or torrent name, with find looking the title up, and saves them when they are
// new. It returns their ids, for the caller to link its row to.
func matchName(client *tmdb.Client, raw string, find titleFinder, say func(string)) (metaDataId, episodeId null.Int64, err error) {
	ctx := context.Background()
	tor, err := ptnutil.SafeParse(raw)
	if err != nil {
		return metaDataId, episodeId, noMatchError{err}
	}

	say(tor.Title)
	md, genres, err := find(*tor)
	if err != nil {
		return metaDataId, episodeId, err
	}

	// get the episode before saving a new series, so that an episode TMDB does
	// not know leaves no series without episodes behind
	var ep *m.Episode
	if md.Series.Valid && md.Series.Bool {
		say(fmt.Sprintf("%s S%dE%d", md.Title.String, tor.Season, tor.Episode))
		if ep, err = GetEpisodeFromTMDB(client, *tor, md); err != nil {
			return metaDataId, episodeId, err
		}
	}

	if !md.ID.Valid {
		log.Printf("inserting metadata to DB: %s\n", md.Title.String)
		if err = md.Insert(ctx, db.DB, boil.Infer()); err != nil {
			return metaDataId, episodeId, err
		}
		if len(genres) > 0 {
			if err := db.SaveGenresForMetaData(md.ID.Int64, genres); err != nil {
				log.Printf("Warning: Could not save genres for metadata %d: %v", md.ID.Int64, err)
			}
		}
	}

	if ep != nil {
		if !ep.ID.Valid {
			log.Printf("inserting episode to DB: %s S%dE%d\n", md.Title.String, tor.Season, tor.Episode)
			ep.MetaDataId = md.ID
			if err = ep.Insert(ctx, db.DB, boil.Infer()); err != nil {
				return metaDataId, episodeId, err
			}
			// a new episode means the series is not watched to the end any more
			_, _ = m.UserMetaData(qm.Where("metaDataId = ?", md.ID)).UpdateAll(ctx, db.DB, m.M{"isWatched": false})
		}
		episodeId = ep.ID
	}
	return md.ID, episodeId, nil
}

// noMatchError is a failed match that trying again will not change, as TMDB
// has no such title or episode, or the name could not be parsed. Other errors
// (a failed request, TMDB down, the database busy) are worth another try.
type noMatchError struct{ error }

func (e noMatchError) Unwrap() error { return e.error }

// isNoMatch says whether a match failed for good: a noMatchError, or TMDB
// answering that what was asked for does not exist.
func isNoMatch(err error) bool {
	var nm noMatchError
	if errors.As(err, &nm) {
		return true
	}
	var te tmdb.Error
	return errors.As(err, &te) && te.StatusCode == tmdbResourceNotFound
}

// saveMatchFailure records why the row id of table (mediaFile or torrentFile)
// could not be matched. Its links stay as they are: there is no title to point
// them at, and a metaDataId of 0 would break the foreign key.
func saveMatchFailure(table string, id int64, err error) {
	log.Printf("could not match %s %d: %v", table, id, err)
	status := statusError
	if isNoMatch(err) {
		status = statusUnmatched
	}
	if _, uerr := db.DB.Exec(`UPDATE `+table+` SET status = ?, scanError = ? WHERE id = ?`, status, err.Error(), id); uerr != nil {
		log.Printf("could not save why %s %d was not matched: %v", table, id, uerr)
	}
}
