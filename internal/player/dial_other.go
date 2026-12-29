//go:build !windows

package player

import (
	"io"
	"os"
	"os/exec"
	"syscall"
)

// dial starts mpv with one end of a private line, so there is no socket on
// the disk.
func dial(c *exec.Cmd, args []string, url string) (io.ReadWriteCloser, error) {
	p, err := syscall.Socketpair(syscall.AF_UNIX, syscall.SOCK_STREAM, 0)
	if err != nil {
		return nil, err
	}
	syscall.CloseOnExec(p[0])
	syscall.CloseOnExec(p[1])
	syscall.SetNonblock(p[0], true)
	ours, theirs := os.NewFile(uintptr(p[0]), "nest"), os.NewFile(uintptr(p[1]), "mpv")
	defer theirs.Close()
	c.ExtraFiles = []*os.File{theirs} // becomes number 3
	c.Args = append(append(c.Args, args...), "--input-ipc-client=fd://3", "--", url)
	if err := c.Start(); err != nil {
		ours.Close()
		return nil, err
	}
	return ours, nil
}
