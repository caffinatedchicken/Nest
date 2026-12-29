package room

import (
	"bytes"
	"context"
	"math/rand/v2"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/caffinatedchicken/nest/internal/stash"
)

func noise(n int) []byte {
	b := make([]byte, n)
	r := rand.NewChaCha8([32]byte{1})
	r.Read(b)
	return b
}

func put(t *testing.T, p string, b []byte) {
	t.Helper()
	os.MkdirAll(filepath.Dir(p), 0o755)
	if err := os.WriteFile(p, b, 0o644); err != nil {
		t.Fatal(err)
	}
}

func same(t *testing.T, p string, want []byte) {
	t.Helper()
	if b, err := os.ReadFile(p); err != nil || !bytes.Equal(b, want) {
		t.Fatalf("%s: %d bytes, %v", p, len(b), err)
	}
}

func TestYoink(t *testing.T) {
	r := open(t)
	a, _ := r.letIn("A", "anna", "pizza")
	b, _ := r.letIn("B", "bent", "pizza")
	next(t, a, "join")
	src, dst := t.TempDir(), t.TempDir()
	t.Cleanup(func() { a.desk.shares.Close(); r.h.desk.shares.Close() })
	big := noise(5<<20 + 123)
	put(t, filepath.Join(src, "music", "tyske kirke slagere - vol.4 (flac)", "01 orgel.flac"), big)
	put(t, filepath.Join(src, "music", "tyske kirke slagere - vol.4 (flac)", "cd2", "02 mere orgel.flac"), noise(stash.Chunk))
	put(t, filepath.Join(src, "music", "tyske kirke slagere - vol.4 (flac)", "empty.txt"), nil)
	if err := a.Shelf().Share(src, "stuff"); err != nil {
		t.Fatal(err)
	}
	if m := next(t, b, "shares"); m.From != "anna" || m.Text != "stuff" {
		t.Fatal(m)
	}
	ctx := context.Background()
	if l, err := b.Shelf().Look(ctx, "ANNA", ""); err != nil || len(l) != 1 || l[0].Name != "stuff" {
		t.Fatal(l, err)
	}
	name, p := Split("@anna/stuff/music/tyske kirke slagere - vol.4 (flac)")
	var last Progress
	where, err := b.Shelf().Yoink(ctx, name, p, dst, func(p Progress) { last = p })
	if err != nil {
		t.Fatal(err)
	}
	if filepath.Base(where) != "tyske kirke slagere - vol.4 (flac)" || last.Files != 3 || last.Got != last.Bytes {
		t.Fatal(where, last)
	}
	same(t, filepath.Join(where, "01 orgel.flac"), big)
	same(t, filepath.Join(where, "cd2", "02 mere orgel.flac"), noise(stash.Chunk))
	same(t, filepath.Join(where, "empty.txt"), nil)
	if m := next(t, a, "took"); m.From != "bent" || !strings.Contains(m.Text, "vol.4") {
		t.Fatal(m)
	}
	// Again: a new folder, nothing written over. The host can do it too, and
	// the other way round.
	again, err := r.h.Shelf().Yoink(ctx, "anna", p, dst, func(Progress) {})
	if err != nil || again == where {
		t.Fatal(again, err)
	}
	if err := r.h.Shelf().Share(filepath.Join(src, "music"), "tunes"); err != nil {
		t.Fatal(err)
	}
	one, err := b.Shelf().Yoink(ctx, "host", "tunes/tyske kirke slagere - vol.4 (flac)/01 ORGEL.flac", dst, func(Progress) {})
	if err != nil || filepath.Base(one) != "01 orgel.flac" {
		t.Fatal(one, err)
	}
	same(t, one, big)
	for _, p := range []string{"stuff/nothing", "stuff/../x", "x", ""} {
		if w, err := b.Shelf().Yoink(ctx, "anna", p, dst, func(Progress) {}); err == nil {
			t.Error("yoinked", p, w)
		}
	}
	if _, err := b.Shelf().Yoink(ctx, "nobody", "stuff", dst, func(Progress) {}); err != ErrNoSuch {
		t.Error(err)
	}
	a.Shelf().Unshare("stuff")
	if _, err := b.Shelf().Look(ctx, "anna", "stuff"); err == nil {
		t.Error("still there")
	}
}

// Stopping, or somebody leaving, must not leave half files behind.
func TestHalfFiles(t *testing.T) {
	r := open(t)
	a, _ := r.letIn("A", "anna", "pizza")
	b, _ := r.letIn("B", "bent", "pizza")
	next(t, a, "join")
	src := t.TempDir()
	t.Cleanup(func() { a.desk.shares.Close() })
	put(t, filepath.Join(src, "big.bin"), noise(40<<20))
	a.Shelf().Share(src, "s")
	half(t, b, func(cancel func()) { cancel() }, "stop")
	half(t, b, func(func()) { a.l.c.Close() }, "leave")
}

func half(t *testing.T, b *Guest, stop func(func()), name string) {
	t.Helper()
	dst := t.TempDir()
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	did, start := false, time.Now()
	_, err := b.Shelf().Yoink(ctx, "anna", "s/big.bin", dst, func(p Progress) {
		if p.Got > 1<<20 && !did {
			did = true
			stop(cancel)
		}
	})
	if err == nil {
		t.Fatal(name, ": finished anyway")
	}
	if d := time.Since(start); d > 20*time.Second {
		t.Fatal(name, ": hung for", d)
	}
	if es, _ := os.ReadDir(dst); len(es) != 0 {
		t.Fatal(name, ": left", es)
	}
}

func TestFileChangesOnTheWay(t *testing.T) {
	r := open(t)
	a, _ := r.letIn("A", "anna", "pizza")
	src, dst := t.TempDir(), t.TempDir()
	t.Cleanup(func() { a.desk.shares.Close() })
	f := filepath.Join(src, "x.bin")
	put(t, f, noise(20<<20))
	a.Shelf().Share(src, "s")
	r.event("shares")
	did := false
	_, err := r.h.Shelf().Yoink(context.Background(), "anna", "s/x.bin", dst, func(p Progress) {
		if p.Got > 1<<20 && !did {
			did = true
			os.Chtimes(f, time.Now(), time.Now().Add(time.Hour))
		}
	})
	if err != ErrChanged {
		t.Fatal(err)
	}
}
