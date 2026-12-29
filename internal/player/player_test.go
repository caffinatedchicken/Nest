package player

import (
	"bytes"
	"context"
	"io"
	"net/http"
	"strings"
	"testing"
)

func TestStage(t *testing.T) {
	song := append([]byte("fLaC\x00\x00\x00\x22"), bytes.Repeat([]byte{1, 2, 3, 0xff}, 5000)...)
	s, err := Open("abba på panfløjte.FLAC", song[:512], func(context.Context) io.ReadSeeker { return bytes.NewReader(song) })
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(s.URL, "abba") || !strings.HasPrefix(s.URL, "http://127.0.0.1:") {
		t.Fatal(s.URL)
	}
	get := func(url, host, rng, method string) (*http.Response, []byte) {
		r, _ := http.NewRequest(method, url, nil)
		if host != "" {
			r.Host = host
		}
		if rng != "" {
			r.Header.Set("Range", rng)
		}
		a, err := http.DefaultClient.Do(r)
		if err != nil {
			return nil, nil
		}
		defer a.Body.Close()
		b, _ := io.ReadAll(a.Body)
		return a, b
	}
	if a, b := get(s.URL, "", "", "GET"); a.StatusCode != 200 || !bytes.Equal(b, song) || a.Header.Get("Content-Type") != "audio/flac" {
		t.Fatal(a.Status, len(b))
	}
	if a, b := get(s.URL, "", "bytes=100-199", "GET"); a.StatusCode != 206 || !bytes.Equal(b, song[100:200]) {
		t.Fatal(a.Status, len(b))
	}
	root := s.URL[:strings.Index(s.URL[8:], "/")+8]
	for _, x := range [][3]string{{root + "/", "", "GET"}, {root + "/x/play.flac", "", "GET"}, {s.URL + "x", "", "GET"}, {s.URL, "evil.example", "GET"}, {s.URL, "", "POST"}} {
		if a, b := get(x[0], x[1], "", x[2]); a.StatusCode != 404 || len(b) != 0 {
			t.Error(x, a.Status, len(b))
		}
	}
	s.Close()
	if a, _ := get(s.URL, "", "", "GET"); a != nil {
		t.Error("still playing")
	}
}

func TestWhatMayPlay(t *testing.T) {
	r := func(context.Context) io.ReadSeeker { return bytes.NewReader(nil) }
	for _, n := range []string{"a.m3u", "a.m3u8", "a.pls", "a.exe", "a.mp3.exe", "a", "a.html", "a.xspf"} {
		if _, err := Open(n, []byte{0, 1, 2}, r); err != ErrKind {
			t.Error(n, err)
		}
	}
	for _, h := range []string{"#EXTM3U\nhttp://evil.example/x", "[playlist]\nFile1=http://x", "<?xml version=\"1.0\"?><playlist>", "<html>", "\n\n  http://evil.example"} {
		if _, err := Open("song.mp3", []byte(h), r); err != ErrDisguise {
			t.Error(h, err)
		}
	}
}
