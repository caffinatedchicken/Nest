package player

import (
	"crypto/rand"
	"io"
	"os"
	"os/exec"
	"time"
)

// dial starts mpv with a named pipe that has a name nobody can guess.
func dial(c *exec.Cmd, args []string, url string) (io.ReadWriteCloser, error) {
	pipe := `\\.\pipe\nest-` + rand.Text()
	c.Args = append(append(c.Args, args...), "--input-ipc-server="+pipe, "--", url)
	if err := c.Start(); err != nil {
		return nil, err
	}
	var err error
	for end := time.Now().Add(15 * time.Second); time.Now().Before(end); time.Sleep(50 * time.Millisecond) {
		var f *os.File
		if f, err = os.OpenFile(pipe, os.O_RDWR, 0); err == nil {
			return f, nil
		}
	}
	c.Process.Kill()
	return nil, err
}
