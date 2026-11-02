package server

// What the server streams right now, for the Streaming card on the settings
// page: library files (/file/), torrents played while they download
// (/engine/stream/), live TV (/stream/, /stream-ts/) and the mpv players it
// started. Nothing is stored; an HTTP stream is forgotten a while after its
// player stops asking for data, an mpv player when it exits.

import (
	"context"
	"encoding/json"
	"fmt"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/gorilla/websocket"
	"github.com/volatiletech/sqlboiler/v4/queries/qm"

	"go-poc/db"
	"go-poc/engine"
	"go-poc/models"
)

type streamKind string

const (
	streamFile    streamKind = "file"
	streamTorrent streamKind = "torrent"
	streamLive    streamKind = "live"
	streamMpv     streamKind = "mpv"
)

// thisComputer is the Device of what plays on the server's own machine.
const thisComputer = "this computer"

// streamIdle is how long an HTTP stream stays listed after its last request
// ends: players fetch in bursts, and a live channel asks for a segment every
// few seconds.
const streamIdle = 30 * time.Second

// rateWindow is how far back Rate looks.
const rateWindow = 3 * time.Second

// Stream is one row of the Streaming card.
type Stream struct {
	Kind  streamKind `json:"kind"`
	Title string     `json:"title"`
	// Device is the address the stream goes to, or thisComputer.
	Device string `json:"device"`
	// User is the profile watching, when known: only mpv players, which are
	// started by a logged-in request; stream URLs carry no login.
	User      string    `json:"user,omitempty"`
	Started   time.Time `json:"started"`
	BytesSent int64     `json:"bytesSent"`
	// Rate is in bytes per second over the last rateWindow.
	Rate float64 `json:"rate"`
	// Position, Duration (seconds) and Paused come from mpv's progress pings.
	Position float64 `json:"position,omitempty"`
	Duration float64 `json:"duration,omitempty"`
	Paused   bool    `json:"paused,omitempty"`
}

// httpStream is a Stream served over HTTP: one player's requests for one thing.
type httpStream struct {
	Stream
	inFlight    int // requests being served
	lastSeen    time.Time
	windowStart time.Time
	windowBytes int64
}

// rate is the bytes per second sent since windowStart, or over the last full
// window while the current one is young.
func (st *httpStream) rate(now time.Time) float64 {
	if elapsed := now.Sub(st.windowStart); elapsed >= rateWindow {
		return float64(st.windowBytes) / elapsed.Seconds()
	}
	return st.Rate
}

// mpvStream is an mpv player the server started; tag is the rooster-id its
// progress pings come back with ("" when it sends none).
type mpvStream struct {
	Stream
	tag string
}

// streamTarget says what a request streams: requests with the same key are
// one Stream. title is only asked for when the stream first shows up.
// restart replaces a listed stream with the same key, for a request that
// opens a new one (a live channel being switched).
type streamTarget struct {
	key     string
	title   func() string
	restart bool
}

type streamRegistry struct {
	sync.Mutex
	http map[string]*httpStream
	mpv  map[int]*mpvStream // by process id
	now  func() time.Time
}

func newStreamRegistry(now func() time.Time) *streamRegistry {
	return &streamRegistry{http: map[string]*httpStream{}, mpv: map[int]*mpvStream{}, now: now}
}

var streams = newStreamRegistry(time.Now)

// open counts a request toward its stream, listing the stream if it is new.
func (sr *streamRegistry) open(kind streamKind, device string, t streamTarget) *httpStream {
	key := string(kind) + "|" + device + "|" + t.key
	if st := sr.join(key, t); st != nil {
		return st
	}
	// the title may need the database, so it is looked up outside the lock
	title := t.title()
	sr.Lock()
	defer sr.Unlock()
	if st := sr.joinLocked(key, t); st != nil {
		return st // another request listed it meanwhile
	}
	now := sr.now()
	st := &httpStream{
		Stream:      Stream{Kind: kind, Title: title, Device: device, Started: now},
		inFlight:    1,
		lastSeen:    now,
		windowStart: now,
	}
	sr.http[key] = st
	return st
}

func (sr *streamRegistry) join(key string, t streamTarget) *httpStream {
	sr.Lock()
	defer sr.Unlock()
	return sr.joinLocked(key, t)
}

// joinLocked counts a request toward the listed stream at key, if there is
// one it may join.
func (sr *streamRegistry) joinLocked(key string, t streamTarget) *httpStream {
	st, ok := sr.http[key]
	if !ok || t.restart {
		return nil
	}
	st.inFlight++
	st.lastSeen = sr.now()
	return st
}

func (sr *streamRegistry) close(st *httpStream) {
	sr.Lock()
	defer sr.Unlock()
	st.inFlight--
	st.lastSeen = sr.now()
}

func (sr *streamRegistry) sent(st *httpStream, n int) {
	sr.Lock()
	defer sr.Unlock()
	now := sr.now()
	if now.Sub(st.windowStart) >= rateWindow {
		st.Rate = st.rate(now)
		st.windowStart = now
		st.windowBytes = 0
	}
	st.windowBytes += int64(n)
	st.BytesSent += int64(n)
	st.lastSeen = now
}

func (sr *streamRegistry) startMpv(pid int, user, title, tag string) {
	sr.Lock()
	defer sr.Unlock()
	sr.mpv[pid] = &mpvStream{
		Stream: Stream{Kind: streamMpv, Title: title, Device: thisComputer, User: user, Started: sr.now()},
		tag:    tag,
	}
}

func (sr *streamRegistry) stopMpv(pid int) {
	sr.Lock()
	defer sr.Unlock()
	delete(sr.mpv, pid)
}

// mpvProgress updates the mpv player whose rooster-id is tag.
func (sr *streamRegistry) mpvProgress(tag string, p ProgressPing) {
	if tag == "" {
		return
	}
	sr.Lock()
	defer sr.Unlock()
	for _, st := range sr.mpv {
		if st.tag == tag {
			if p.Title != "" {
				st.Title = p.Title
			}
			st.Position, st.Duration, st.Paused = p.TimePos, p.Duration, p.Paused
		}
	}
}

// list is what is streaming now, oldest first. HTTP streams idle for longer
// than streamIdle are dropped.
func (sr *streamRegistry) list() []Stream {
	sr.Lock()
	defer sr.Unlock()
	now := sr.now()
	list := []Stream{}
	for key, st := range sr.http {
		if st.inFlight <= 0 && now.Sub(st.lastSeen) > streamIdle {
			delete(sr.http, key)
			continue
		}
		s := st.Stream
		s.Rate = st.rate(now)
		list = append(list, s)
	}
	for _, st := range sr.mpv {
		list = append(list, st.Stream)
	}
	sort.Slice(list, func(i, j int) bool { return list[i].Started.Before(list[j].Started) })
	return list
}

// trackStream counts what next sends toward the stream target names.
func trackStream(kind streamKind, target func(*http.Request) streamTarget, next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		st := streams.open(kind, deviceOf(r), target(r))
		defer streams.close(st)
		next(&countingWriter{ResponseWriter: w, st: st}, r)
	}
}

// countingWriter counts the bytes of a response as they are written. It has
// no ReadFrom on purpose: http.ServeFile would hand the whole range to the
// socket in one call, and the rate would only move when it finished.
type countingWriter struct {
	http.ResponseWriter
	st *httpStream
}

func (w *countingWriter) Write(p []byte) (int, error) {
	n, err := w.ResponseWriter.Write(p)
	streams.sent(w.st, n)
	return n, err
}

// Unwrap lets http.ResponseController reach the real writer.
func (w *countingWriter) Unwrap() http.ResponseWriter {
	return w.ResponseWriter
}

// deviceOf names the device a request came from.
func deviceOf(r *http.Request) string {
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		host = r.RemoteAddr
	}
	if ip := net.ParseIP(host); ip != nil && ip.IsLoopback() {
		return thisComputer
	}
	return host
}

// fileStreamTarget is a /file/<id>/... request: the library file it serves.
func fileStreamTarget(r *http.Request) streamTarget {
	id, _, _ := strings.Cut(strings.TrimPrefix(r.URL.Path, "/file/"), "/")
	return streamTarget{key: id, title: func() string {
		n, err := strconv.ParseInt(id, 10, 64)
		if err != nil || db.DB == nil {
			return id
		}
		mf, err := models.MediaFiles(qm.Where("id = ?", n)).One(context.Background(), db.DB)
		if err != nil || !mf.Path.Valid {
			return id
		}
		return fileTitle(mf.Path.String)
	}}
}

// torrentStreamTarget is an /engine/stream/<hash>/<index>/... request: the
// torrent file it serves.
func torrentStreamTarget(r *http.Request) streamTarget {
	parts := strings.SplitN(strings.TrimPrefix(r.URL.Path, "/engine/stream/"), "/", 3)
	if len(parts) < 2 {
		return streamTarget{key: r.URL.Path, title: func() string { return r.URL.Path }}
	}
	hash, index := strings.ToLower(parts[0]), parts[1]
	return streamTarget{key: hash + "/" + index, title: func() string {
		st, err := engine.Get(hash)
		if err != nil {
			return hash
		}
		for _, f := range st.Files {
			if strconv.Itoa(f.Index) == index {
				return fileTitle(f.Path)
			}
		}
		return st.Name
	}}
}

// liveStreamTarget is a live TV request. A device watches one channel at a
// time, so all its requests are one stream: /stream/ opens a channel (and
// names it), /stream-ts/ fetches its playlists and segments.
func liveStreamTarget(r *http.Request) streamTarget {
	path := strings.TrimPrefix(r.URL.Path, "/stream/")
	if path == r.URL.Path {
		return streamTarget{title: func() string { return "Live TV" }}
	}
	return streamTarget{restart: true, title: func() string { return liveChannelName(path) }}
}

// liveChannelName is the name of the channel at path (live/<user>/<password>/<id>.m3u8).
func liveChannelName(path string) string {
	id, err := strconv.Atoi(strings.TrimSuffix(filepath.Base(path), filepath.Ext(path)))
	if err != nil {
		return "Live TV"
	}
	file, err := os.ReadFile("live_streams.json")
	if err != nil {
		return fmt.Sprintf("Channel %d", id)
	}
	var list []XtreamStream
	if json.Unmarshal(file, &list) == nil {
		for _, s := range list {
			if s.StreamID == id {
				return s.Name
			}
		}
	}
	return fmt.Sprintf("Channel %d", id)
}

// fileTitle is a file's name without its folder and extension.
func fileTitle(path string) string {
	base := filepath.Base(path)
	return strings.TrimSuffix(base, filepath.Ext(base))
}

// trackMpv lists the mpv player pid, playing url for user, until wait returns
// (the player exited); tag is the rooster-id its progress pings come back with.
func trackMpv(user profile, url, tag string, pid int, wait func() error) {
	streams.startMpv(pid, user.FirstName, fileTitle(url), tag)
	go func() {
		wait()
		streams.stopMpv(pid)
	}()
}

// GetStreams answers the Streaming card: what is streaming now.
func (s *Server) GetStreams(c *websocket.Conn, req PayloadRequest) {
	transmitPromiseResponse(c, req, streams.list())
}
