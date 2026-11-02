package server

import (
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

// newTestStreams swaps in an empty registry with a clock the test moves.
func newTestStreams(t *testing.T) *time.Time {
	now := time.Date(2026, 11, 3, 20, 0, 0, 0, time.UTC)
	old := streams
	streams = newStreamRegistry(func() time.Time { return now })
	t.Cleanup(func() { streams = old })
	return &now
}

func serveFrom(h http.HandlerFunc, path, remote string) {
	r := httptest.NewRequest(http.MethodGet, path, nil)
	r.RemoteAddr = remote
	h(httptest.NewRecorder(), r)
}

func writeBytes(n int) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		io.WriteString(w, strings.Repeat("x", n))
	}
}

func keyTarget(title string) func(*http.Request) streamTarget {
	return func(r *http.Request) streamTarget {
		return streamTarget{key: r.URL.Path, title: func() string { return title }}
	}
}

func TestStreamRequestsOfOnePlayerAreOneStream(t *testing.T) {
	newTestStreams(t)
	pathTitle := func(r *http.Request) streamTarget {
		return streamTarget{key: r.URL.Path, title: func() string { return r.URL.Path }}
	}
	h := trackStream(streamFile, pathTitle, writeBytes(100))

	serveFrom(h, "/file/1", "192.168.1.20:5000")
	serveFrom(h, "/file/1", "192.168.1.20:5001")
	serveFrom(h, "/file/1", "192.168.1.30:5000")
	serveFrom(h, "/file/2", "192.168.1.20:5002")

	sent := map[string]int64{}
	for _, s := range streams.list() {
		sent[s.Device+" "+s.Title] = s.BytesSent
	}
	want := map[string]int64{
		"192.168.1.20 /file/1": 200,
		"192.168.1.30 /file/1": 100,
		"192.168.1.20 /file/2": 100,
	}
	if len(sent) != len(want) {
		t.Fatalf("got streams %v, want %v", sent, want)
	}
	for k, v := range want {
		if sent[k] != v {
			t.Errorf("%s sent %d bytes, want %d", k, sent[k], v)
		}
	}
}

func TestStreamIsForgottenAfterItsPlayerGoesQuiet(t *testing.T) {
	now := newTestStreams(t)
	h := trackStream(streamFile, keyTarget("Movie"), writeBytes(10))
	serveFrom(h, "/file/1", "127.0.0.1:5000")

	*now = now.Add(streamIdle)
	if list := streams.list(); len(list) != 1 || list[0].Device != thisComputer {
		t.Fatalf("got %+v, want the stream from this computer still listed", list)
	}
	*now = now.Add(time.Second)
	if list := streams.list(); len(list) != 0 {
		t.Fatalf("got %+v, want nothing once the player was quiet for longer than streamIdle", list)
	}
}

func TestStreamWithARequestInFlightStaysListed(t *testing.T) {
	now := newTestStreams(t)
	st := streams.open(streamTorrent, "this computer", streamTarget{key: "abc/0", title: func() string { return "Show" }})

	*now = now.Add(time.Hour)
	if len(streams.list()) != 1 {
		t.Fatal("a stream with an open request was dropped")
	}
	streams.close(st)
	*now = now.Add(streamIdle + time.Second)
	if len(streams.list()) != 0 {
		t.Fatal("a closed, quiet stream was kept")
	}
}

func TestStreamRateCoversTheLastWindow(t *testing.T) {
	now := newTestStreams(t)
	st := streams.open(streamFile, "this computer", streamTarget{key: "1", title: func() string { return "Movie" }})
	streams.sent(st, 3000)
	*now = now.Add(rateWindow)
	if got := streams.list()[0].Rate; got != 1000 {
		t.Errorf("rate after 3000 bytes in %v is %v, want 1000", rateWindow, got)
	}
	// nothing sent for a while: the rate falls instead of keeping the old value
	*now = now.Add(2 * rateWindow)
	if got := streams.list()[0].Rate; got != 1000.0/3 {
		t.Errorf("rate after a stall is %v, want %v", got, 1000.0/3)
	}
}

func TestOpeningALiveChannelReplacesTheDevicesLastOne(t *testing.T) {
	newTestStreams(t)
	target := func(name string) func(*http.Request) streamTarget {
		return func(r *http.Request) streamTarget {
			t := liveStreamTarget(r)
			if t.restart {
				t.title = func() string { return name }
			}
			return t
		}
	}
	serveFrom(trackStream(streamLive, target("News"), writeBytes(0)), "/stream/live/u/p/1.m3u8", "10.0.0.5:1")
	serveFrom(trackStream(streamLive, target("unused"), writeBytes(500)), "/stream-ts/host/seg1.ts", "10.0.0.5:2")
	serveFrom(trackStream(streamLive, target("Sports"), writeBytes(0)), "/stream/live/u/p/2.m3u8", "10.0.0.5:3")

	list := streams.list()
	if len(list) != 1 || list[0].Title != "Sports" || list[0].BytesSent != 0 {
		t.Fatalf("got %+v, want only the Sports channel, counted from zero", list)
	}
}

func TestMpvPlayerIsListedUntilItExits(t *testing.T) {
	newTestStreams(t)
	exited := make(chan struct{})
	done := make(chan struct{})
	trackMpv(profile{FirstName: "Dana"}, `C:\Movies\Heat (1995).mkv`, "3:movie-7", 4242, func() error {
		<-exited
		defer close(done)
		return nil
	})

	streams.mpvProgress("3:movie-7", ProgressPing{Title: "Heat", TimePos: 60, Duration: 600, Paused: true})
	streams.mpvProgress("", ProgressPing{Title: "untagged"})
	list := streams.list()
	if len(list) != 1 {
		t.Fatalf("got %+v, want the mpv player", list)
	}
	if s := list[0]; s.Title != "Heat" || s.Device != thisComputer || s.User != "Dana" || s.Position != 60 || !s.Paused {
		t.Errorf("got %+v, want Dana watching Heat on this computer, paused at 60s", s)
	}

	close(exited)
	<-done
	for i := 0; i < 100 && len(streams.list()) > 0; i++ {
		time.Sleep(time.Millisecond)
	}
	if list := streams.list(); len(list) != 0 {
		t.Fatalf("got %+v, want nothing once mpv exited", list)
	}
}

func TestLiveChannelNameWithoutTheChannelList(t *testing.T) {
	t.Chdir(t.TempDir())
	if got := liveChannelName("live/u/p/42.m3u8"); got != "Channel 42" {
		t.Errorf("got %q, want Channel 42", got)
	}
}

func TestTwoMpvPlayersOfOneFileAreTwoStreams(t *testing.T) {
	newTestStreams(t)
	streams.startMpv(1, "Dana", "Heat", "")
	streams.startMpv(2, "Noa", "Heat", "")
	if n := len(streams.list()); n != 2 {
		t.Fatalf("got %d streams, want 2", n)
	}
	streams.stopMpv(1)
	if list := streams.list(); len(list) != 1 || list[0].User != "Noa" {
		t.Fatalf("got %+v, want only Noa's player", list)
	}
}

func TestStreamTitleIsLookedUpOnce(t *testing.T) {
	newTestStreams(t)
	lookups := 0
	target := func(r *http.Request) streamTarget {
		return streamTarget{key: "1", title: func() string { lookups++; return "Movie" }}
	}
	h := trackStream(streamFile, target, writeBytes(10))
	for i := 0; i < 5; i++ {
		serveFrom(h, "/file/1", "192.168.1.20:5000")
	}
	if lookups != 1 {
		t.Errorf("the title was looked up %d times for one stream, want 1", lookups)
	}
}

func TestCountingWriterLetsResponseControllerReachTheRealWriter(t *testing.T) {
	newTestStreams(t)
	rec := httptest.NewRecorder()
	h := trackStream(streamLive, liveStreamTarget, func(w http.ResponseWriter, r *http.Request) {
		if err := http.NewResponseController(w).Flush(); err != nil {
			t.Errorf("Flush through the counting writer: %v", err)
		}
	})
	h(rec, httptest.NewRequest(http.MethodGet, "/stream-ts/host/seg.ts", nil))
	if !rec.Flushed {
		t.Error("the response was not flushed")
	}
}
