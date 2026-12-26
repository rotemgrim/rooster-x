package server

import (
	"encoding/json"
	"fmt"
	"github.com/gorilla/websocket"
	"log"
	"runtime/debug"
)

type PayloadRequest struct {
	UserId       int         `json:"userId"`
	ReplyChannel string      `json:"replyChannel"`
	Route        string      `json:"route"`
	Data         interface{} `json:"data"`
	// User is the profile of UserId, looked up once when the request arrives.
	User profile `json:"-"`
}

var routes = make(map[string]func(*websocket.Conn, PayloadRequest))

func (s *Server) SetRoutes() {
	s.on("full-sweep", s.FullSweep)
	s.on("sync-torrents", s.SyncTorrents)
	s.on("get-media", s.GetAllMedia)
	s.onTitle("get-episodes", titleField("metaDataId"), s.GetAllEpisodes)
	s.onTitle("get-media-files", titleField("metaDataId"), s.GetMediaFilesByMetaId)
	s.onTitle("get-torrent-sizes", titleField("metaDataId"), s.GetTorrentSizes)
	s.on("open-external", s.OpenExternal)
	s.on("open-in-mpv", s.OpenInMPV)
	s.on("engine-add", s.EngineAdd)
	s.onUnlimited("engine-add-torrent-file", s.EngineAddTorrentFile)
	s.on("engine-status", s.EngineStatus)
	s.onUnlimited("engine-list", s.EngineList)
	s.onUnlimited("engine-remove", s.EngineRemove)
	s.on("engine-pause", s.EnginePause)
	s.on("engine-set-sequential", s.EngineSetSequential)
	s.on("engine-set-files-wanted", s.EngineSetFilesWanted)
	s.onUnlimited("engine-get-settings", s.EngineGetSettings)
	s.onUnlimited("engine-save-settings", s.EngineSaveSettings)
	s.on("set-watched", s.SetWatched)
	s.onTitle("get-meta-data-by-file-id", titleOfFile, s.GetMetaDataByFileId)
	s.onTitle("get-meta-data", titleField("id"), s.GetMetaDataById)
	s.on("get-all-genres", s.GetAllGenres)
	s.onAdmin("get-streams", s.GetStreams)

	s.on("get-trailer", s.GetTrailer)
	s.on("get-imdb-rating", s.GetImdbRating)
	s.on("enrich-metadata", s.EnrichMetaData)
	s.on("refresh-episodes", s.RefreshEpisodes)
	s.onUnlimited("rematch-torrent", s.RematchTorrent)
	s.onUnlimited("search-torrent-titles", s.SearchTorrentTitles)

	s.on("get-channels", s.GetChannels)
	s.on("fetch-channel-icon", s.FetchChannelIcon)

	// Lists (per-user playlists of metaData items)
	s.on("get-lists", s.GetLists)
	s.on("create-list", s.CreateList)
	s.on("update-list", s.UpdateList)
	s.on("delete-list", s.DeleteList)
	s.on("get-list-items", s.GetListItems)
	s.on("add-list-item", s.AddListItem)
	s.on("remove-list-item", s.RemoveListItem)
	s.on("reorder-list-items", s.ReorderListItems)
	s.on("get-lists-containing", s.GetListsContaining)

	// MPV watch progress
	s.on("get-watch-progress", s.GetWatchProgress)
	s.on("get-watch-progress-bulk", s.GetWatchProgressBulk)

	s.setUserRoutes()
	s.setSetupRoutes()
}

func (s *Server) RouteMessage(messageType int, message []byte, conn *websocket.Conn) {
	// cut long messages (e.g. an uploaded .torrent) short in the log
	if len(message) > 2000 {
		log.Printf("Received: %s… (%d bytes)", message[:2000], len(message))
	} else {
		log.Printf("Received: %s", message)
	}

	// marshal the message to a struct
	var payload PayloadRequest
	err := json.Unmarshal(message, &payload)
	if err != nil {
		log.Println("Error unmarshalling message:", err)
		return
	}

	// a handler runs on its own goroutine, where a panic would take the whole
	// server down instead of just this connection
	defer func() {
		if r := recover(); r != nil {
			log.Printf("%s panicked: %v\n%s", payload.Route, r, debug.Stack())
			transmitPromiseReject(conn, payload, fmt.Sprintf("%s failed", payload.Route))
		}
	}()

	// route the message into different functions
	if callback, ok := routes[payload.Route]; ok {
		payload.User = requestProfile(payload.UserId)
		callback(conn, payload)
	} else {
		log.Println("Route not found")
		s.RouteNotFound(conn, payload)
	}

}

func (s *Server) on(route string, callback func(*websocket.Conn, PayloadRequest)) {
	routes[route] = callback
}
