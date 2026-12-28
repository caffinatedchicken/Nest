package main

import (
	"os"

	"golang.org/x/sys/windows"
)

// console turns on colours and UTF-8 in the Windows console.
func console() {
	h := windows.Handle(os.Stdout.Fd())
	var m uint32
	if windows.GetConsoleMode(h, &m) == nil {
		windows.SetConsoleMode(h, m|windows.ENABLE_VIRTUAL_TERMINAL_PROCESSING)
	}
	windows.NewLazySystemDLL("kernel32.dll").NewProc("SetConsoleOutputCP").Call(65001)
}

func danish() bool {
	r, _, _ := windows.NewLazySystemDLL("kernel32.dll").NewProc("GetUserDefaultUILanguage").Call()
	return r&0x3ff == 6
}
