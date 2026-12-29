//go:build !windows

package main

func (a *app) firewall(string) { a.say(dim, "fwwin") }
