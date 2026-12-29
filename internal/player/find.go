package player

import (
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
)

func find() string {
	if p := findMPV(); p != "" {
		return p
	}
	return look([]string{"vlc" + exe}, []string{`VideoLAN\VLC\vlc.exe`})
}

func findMPV() string {
	return look([]string{"mpv" + exe}, []string{`mpv\mpv.exe`, `MPV Player\mpv.exe`, `mpv.net\mpvnet.exe`})
}

func look(names, places []string) string {
	for _, n := range names {
		if p, err := exec.LookPath(n); err == nil {
			return p
		}
	}
	for _, base := range []string{os.Getenv("ProgramFiles"), os.Getenv("ProgramFiles(x86)"), filepath.Join(os.Getenv("LOCALAPPDATA"), "Programs")} {
		for _, p := range places {
			if full := filepath.Join(base, p); base != "" && isFile(full) {
				return full
			}
		}
	}
	return ""
}

// exe keeps Windows from picking mpv.com, which is only for the console.
var exe = map[bool]string{true: ".exe"}[runtime.GOOS == "windows"]

func isFile(p string) bool { fi, err := os.Stat(p); return err == nil && fi.Mode().IsRegular() }
