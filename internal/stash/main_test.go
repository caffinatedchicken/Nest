package stash

import (
	"os"
	"path/filepath"
	"runtime"
	"testing"
)

// The temporary folder on Windows is inside AppData, which nest refuses to
// share. So there the tests make their folders here instead.
func TestMain(m *testing.M) {
	if runtime.GOOS == "windows" {
		d, err := os.MkdirTemp(".", "tmp")
		if err != nil {
			panic(err)
		}
		d, _ = filepath.Abs(d)
		os.Setenv("TMP", d)
		os.Setenv("TEMP", d)
		code := m.Run()
		os.RemoveAll(d)
		os.Exit(code)
	}
	os.Exit(m.Run())
}
