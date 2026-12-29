package player

import (
	"os"
	"os/exec"
	"path/filepath"
)

func find() string {
	for _, n := range []string{"mpv", "vlc"} {
		if p, err := exec.LookPath(n); err == nil {
			return p
		}
	}
	for _, base := range []string{os.Getenv("ProgramFiles"), os.Getenv("ProgramFiles(x86)"), filepath.Join(os.Getenv("LOCALAPPDATA"), "Programs")} {
		for _, p := range []string{`mpv\mpv.exe`, `mpv.net\mpvnet.exe`, `VideoLAN\VLC\vlc.exe`} {
			if full := filepath.Join(base, p); base != "" && isFile(full) {
				return full
			}
		}
	}
	return ""
}

func isFile(p string) bool { fi, err := os.Stat(p); return err == nil && fi.Mode().IsRegular() }
