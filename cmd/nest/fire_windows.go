package main

import (
	"os"

	"golang.org/x/sys/windows"
)

// firewall asks Windows, which asks the user, to let nest be reached. The
// rule follows the program, so it survives a new port.
func (a *app) firewall(rest string) {
	exe, err := os.Executable()
	if err != nil {
		a.put(yellow + err.Error() + off)
		return
	}
	args, done := `advfirewall firewall add rule name="nest" dir=in action=allow protocol=TCP program="`+exe+`"`, "fwadd"
	if rest == "fjern" || rest == "remove" {
		args, done = `advfirewall firewall delete rule name="nest" program="`+exe+`"`, "fwdel"
	}
	sys, err := windows.GetSystemDirectory()
	if err != nil {
		a.put(yellow + err.Error() + off)
		return
	}
	p := func(s string) *uint16 { u, _ := windows.UTF16PtrFromString(s); return u }
	if err := windows.ShellExecute(0, p("runas"), p(sys+`\netsh.exe`), p(args), nil, windows.SW_HIDE); err != nil {
		a.say(yellow, "fwno")
		return
	}
	a.say(green, done)
}
