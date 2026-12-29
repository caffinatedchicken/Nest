// Package player lets a media player on this computer play a file that is at
// somebody else's place. The player gets an address that works only from
// this computer, only for that file, and only until it is stopped. Nothing
// is written to the disk by nest.
package player

import (
	"context"
	"crypto/rand"
	"crypto/subtle"
	"errors"
	"io"
	"net"
	"net/http"
	"os/exec"
	"path"
	"path/filepath"
	"strings"
	"time"
)

// kinds is what may be played. Playlists are left out on purpose: they can
// make the player go out on the internet by itself, past the VPN rule.
var kinds = map[string]string{
	".mp3": "audio/mpeg", ".flac": "audio/flac", ".ogg": "audio/ogg", ".oga": "audio/ogg", ".opus": "audio/ogg", ".wav": "audio/wav", ".m4a": "audio/mp4", ".aac": "audio/aac",
	".mkv": "video/x-matroska", ".webm": "video/webm", ".mp4": "video/mp4", ".m4v": "video/mp4", ".mov": "video/quicktime", ".avi": "video/x-msvideo", ".ts": "video/mp2t", ".mpg": "video/mpeg", ".mpeg": "video/mpeg",
}

var (
	ErrKind     = errors.New("not music or film")
	ErrDisguise = errors.New("it is text dressed up as music or film")
	ErrNoPlayer = errors.New("no player found")
)

// Kind says whether a file name can be played.
func Kind(name string) bool { return kinds[strings.ToLower(path.Ext(name))] != "" }

// Stage is one address being played from.
type Stage struct {
	URL   string
	title string
	srv   *http.Server
	stop  context.CancelFunc
}

// Open puts a file on stage. reader makes a fresh reader for each request.
func Open(name string, head []byte, reader func(context.Context) io.ReadSeeker) (*Stage, error) {
	ext := strings.ToLower(path.Ext(name))
	kind := kinds[ext]
	if kind == "" {
		return nil, ErrKind
	}
	if strings.HasPrefix(http.DetectContentType(head), "text/") {
		return nil, ErrDisguise // a playlist called song.mp3
	}
	ln, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		return nil, err
	}
	host := ln.Addr().String()
	where := "/" + rand.Text() + "/play" + ext // the real name stays out of players' histories
	life, stop := context.WithCancel(context.Background())
	s := &Stage{URL: "http://" + host + where, title: name, stop: stop}
	s.srv = &http.Server{ReadHeaderTimeout: 10 * time.Second, Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Host != host || subtle.ConstantTimeCompare([]byte(r.URL.Path), []byte(where)) != 1 || (r.Method != "GET" && r.Method != "HEAD") {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		ctx, cancel := context.WithCancel(r.Context())
		defer cancel()
		defer context.AfterFunc(life, cancel)()
		w.Header().Set("Content-Type", kind)
		w.Header().Set("Cache-Control", "no-store")
		w.Header().Set("X-Content-Type-Options", "nosniff")
		http.ServeContent(w, r, "", time.Time{}, reader(ctx))
	})}
	go s.srv.Serve(ln)
	return s, nil
}

// Close ends the show.
func (s *Stage) Close() { s.stop(); s.srv.Close() }

// Start opens a player. want is a path from the user, or empty to look for
// mpv and VLC in the usual places.
func (s *Stage) Start(want string) (string, error) {
	p := want
	if p == "" {
		p = find()
	}
	if p == "" {
		return "", ErrNoPlayer
	}
	name := strings.ToLower(strings.TrimSuffix(filepath.Base(p), filepath.Ext(p)))
	var args []string
	switch {
	case strings.HasPrefix(name, "mpv"):
		args = []string{"--force-window=yes", "--save-position-on-quit=no", "--ordered-chapters=no", "--ytdl=no", "--force-media-title=" + s.title, "--", s.URL}
	case strings.HasPrefix(name, "vlc"):
		args = []string{"--no-qt-recentplay", "--no-metadata-network-access", "--meta-title=" + s.title, s.URL}
	default:
		args = []string{s.URL}
	}
	c := exec.Command(p, args...)
	if err := c.Start(); err != nil {
		return "", err
	}
	go c.Wait()
	return name, nil
}
