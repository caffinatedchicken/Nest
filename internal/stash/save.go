package stash

import (
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"unicode"
)

// Home is where yoinked things land: a folder called nest in Downloads, or
// beside where the program was started if there is no such folder.
func Home() string {
	if h, err := os.UserHomeDir(); err == nil {
		if d := filepath.Join(h, "Downloads"); isDir(d) {
			return filepath.Join(d, "nest")
		}
	}
	d, err := filepath.Abs("nest-yoinked")
	if err != nil {
		return "nest-yoinked"
	}
	return d
}

func isDir(p string) bool { fi, err := os.Stat(p); return err == nil && fi.IsDir() }

// Safe makes a name from somebody else harmless on every system: no path,
// no device names, nothing Windows would trim or read as something else.
func Safe(name string) string {
	name = strings.Map(func(r rune) rune {
		if strings.ContainsRune(`<>:"/\|?*`, r) || unicode.IsControl(r) || unicode.In(r, unicode.Cf) {
			return '_'
		}
		return r
	}, name)
	name = strings.TrimRight(strings.TrimSpace(name), ". ")
	name = strings.TrimLeft(name, ".")
	if r := []rune(name); len(r) > 150 { // keep the ending, it says what the file is
		ext := []rune(filepath.Ext(name))
		if len(ext) > 12 {
			ext = nil
		}
		name = string(r[:150-len(ext)]) + string(ext)
	}
	base, _, _ := strings.Cut(strings.ToUpper(name), ".")
	switch strings.TrimSpace(base) {
	case "CON", "PRN", "AUX", "NUL", "CONIN$", "CONOUT$", "COM1", "COM2", "COM3", "COM4", "COM5", "COM6", "COM7", "COM8", "COM9", "COM¹", "COM²", "COM³",
		"LPT1", "LPT2", "LPT3", "LPT4", "LPT5", "LPT6", "LPT7", "LPT8", "LPT9", "LPT¹", "LPT²", "LPT³":
		name = "_" + name
	}
	if name == "" {
		name = "_"
	}
	return name
}

// free finds a name nobody uses: x.flac, x (2).flac ...
func free(dir, name string) string {
	ext := filepath.Ext(name)
	stem := strings.TrimSuffix(name, ext)
	for i := 1; ; i++ {
		try := name
		if i > 1 {
			try = stem + " (" + strconv.Itoa(i) + ")" + ext
		}
		if _, err := os.Lstat(filepath.Join(dir, try)); os.IsNotExist(err) {
			return try
		}
	}
}

// Folder makes a new folder in dir and returns its path. It never reuses one
// that is already there.
func Folder(dir, name string) (string, error) {
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return "", err
	}
	p := filepath.Join(dir, free(dir, Safe(name)))
	return p, os.Mkdir(p, 0o755)
}

// File is a file on its way in. It has another name until it is whole.
type File struct {
	dir, name string
	f         *os.File
}

// New starts a file in dir. Nothing that exists is ever written over.
func New(dir, name string) (*File, error) {
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return nil, err
	}
	name = Safe(name)
	f, err := os.OpenFile(filepath.Join(dir, free(dir, name+".nestpart")), os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o644)
	if err != nil {
		return nil, err
	}
	return &File{dir: dir, name: name, f: f}, nil
}

func (f *File) WriteAt(b []byte, off int64) error { _, err := f.f.WriteAt(b, off); return err }

// Done gives the file its real name and returns the path.
func (f *File) Done() (string, error) {
	tmp := f.f.Name()
	err := f.f.Sync()
	if e := f.f.Close(); err == nil {
		err = e
	}
	if err == nil {
		mark(tmp)
		to := filepath.Join(f.dir, free(f.dir, f.name))
		if err = os.Rename(tmp, to); err == nil {
			return to, nil
		}
	}
	os.Remove(tmp)
	return "", err
}

// Drop throws a half file away.
func (f *File) Drop() { f.f.Close(); os.Remove(f.f.Name()) }
