package stash

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func write(t *testing.T, p, s string) {
	t.Helper()
	os.MkdirAll(filepath.Dir(p), 0o755)
	if err := os.WriteFile(p, []byte(s), 0o644); err != nil {
		t.Fatal(err)
	}
}

func shares() *Shares {
	return &Shares{Plain: func(s string) bool { return !strings.ContainsAny(s, "\x1b\u202e") }}
}

func TestShare(t *testing.T) {
	d := t.TempDir()
	in := filepath.Join(d, "music")
	write(t, filepath.Join(d, "secret.txt"), "no")
	write(t, filepath.Join(in, "a.flac"), "orgel")
	write(t, filepath.Join(in, "vol.4 (flac)", "1.flac"), "x")
	write(t, filepath.Join(in, ".ssh", "id"), "key")
	links := os.Symlink(filepath.Join(d, "secret.txt"), filepath.Join(in, "link.txt")) == nil
	os.Symlink(d, filepath.Join(in, "up"))
	s := shares()
	defer s.Close()
	if err := s.Add(in, "stuff"); err != nil {
		t.Fatal(err)
	}
	if s.Add(in, "STUFF") != ErrTaken || s.Add(filepath.Join(d, "nothing"), "x") != ErrNone {
		t.Fatal("add")
	}
	l, more, err := s.List("stuff", 0)
	if err != nil || more || len(l) != 2 || l[0].Name != "vol.4 (flac)" || !l[0].Dir || l[1].Size != 5 {
		t.Fatal(l, more, err)
	}
	if b, size, _, err := s.Read("stuff/a.flac", 2); err != nil || string(b) != "gel" || size != 5 {
		t.Fatal(string(b), size, err)
	}
	for _, p := range []string{"stuff/../secret.txt", "stuff/..", "../secret.txt", "stuff/.ssh/id", "stuff/link.txt", "stuff/up/secret.txt", "stuff//a.flac", "stuff/./a.flac",
		"stuff/a.flac:Zone.Identifier", "stuff/vol.4 (flac)\\..\\..\\secret.txt", "stuff/" + filepath.Join(d, "secret.txt"), "other/a.flac", "", "stuff", "stuff/vol.4 (flac)", "stuff/NUL"} {
		if b, _, _, err := s.Read(p, 0); err == nil {
			t.Errorf("read %q: %q", p, b)
		}
	}
	for _, p := range []string{"stuff/..", "stuff/up", "stuff/.ssh", "stuff/../music", "/etc", "C:\\"} {
		if l, _, err := s.List(p, 0); err == nil {
			t.Errorf("listed %q: %v", p, l)
		}
	}
	t.Log("symbolic links tested:", links)
	if !s.Remove("Stuff") {
		t.Fatal("remove")
	}
	if _, _, _, err := s.Read("stuff/a.flac", 0); err == nil {
		t.Fatal("still readable")
	}
}

func TestTooMuch(t *testing.T) {
	home, _ := os.UserHomeDir()
	bad := []string{filepath.VolumeName(home) + string(filepath.Separator), home, filepath.Dir(home)}
	if runtime.GOOS == "windows" {
		bad = append(bad, `C:\Windows`, `c:\windows\System32`, os.Getenv("LOCALAPPDATA"), os.Getenv("APPDATA"), os.Getenv("ProgramFiles"))
	} else {
		bad = append(bad, "/etc", "/etc/ssl", "/usr")
	}
	for _, b := range bad {
		if err := shares().Add(b, "x"); err != ErrTooMuch && err != ErrNone {
			t.Errorf("%s: %v", b, err)
		}
	}
}

func TestPages(t *testing.T) {
	d := filepath.Join(t.TempDir(), "x")
	for i := 0; i < Page+7; i++ {
		write(t, filepath.Join(d, "f"+strings.Repeat("a", i%50)+string(rune('a'+i/50))), "")
	}
	s := shares()
	defer s.Close()
	s.Add(d, "x")
	a, more, _ := s.List("x", 0)
	b, more2, _ := s.List("x", Page)
	if len(a) != Page || !more || len(b) != 7 || more2 {
		t.Fatal(len(a), more, len(b), more2)
	}
}

func TestSafe(t *testing.T) {
	for in, want := range map[string]string{"tyske kirke slagere - vol.4 (flac)": "tyske kirke slagere - vol.4 (flac)", "../../x": "_.._x", "a:b": "a_b", "NUL.txt": "_NUL.txt", "con": "_con",
		"x. . ": "x", "": "_", "...": "_", "æøå.flac": "æøå.flac", ".bashrc": "bashrc", "C:\\x": "C__x", "a\u202egnp.exe": "a_gnp.exe"} {
		if got := Safe(in); got != want {
			t.Errorf("%q: %q, want %q", in, got, want)
		}
	}
	if l := Safe(strings.Repeat("æ", 300) + ".flac"); len([]rune(l)) != 150 || !strings.HasSuffix(l, ".flac") {
		t.Error(l)
	}
}

func TestSave(t *testing.T) {
	d := filepath.Join(t.TempDir(), "in")
	for i, want := range []string{"a.txt", "a (2).txt", "a (3).txt"} {
		f, err := New(d, "a.txt")
		if err != nil {
			t.Fatal(err)
		}
		f.WriteAt([]byte("lo"), 3)
		f.WriteAt([]byte("hel"), 0)
		p, err := f.Done()
		if err != nil || filepath.Base(p) != want {
			t.Fatal(i, p, err)
		}
		if b, _ := os.ReadFile(p); string(b) != "hello" {
			t.Fatal(string(b))
		}
		if runtime.GOOS == "windows" {
			if b, _ := os.ReadFile(p + ":Zone.Identifier"); !strings.Contains(string(b), "ZoneId=3") {
				t.Fatal("no mark:", string(b))
			}
		}
	}
	f, _ := New(d, "b")
	f.Drop()
	if es, _ := os.ReadDir(d); len(es) != 3 {
		t.Fatal("left something behind", es)
	}
	x, _ := Folder(d, "vol")
	y, _ := Folder(d, "vol")
	if x == y || filepath.Dir(y) != d {
		t.Fatal(x, y)
	}
}
