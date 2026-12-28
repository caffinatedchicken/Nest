//go:build !windows

package main

import (
	"os"
	"strings"
)

func console() {}

func danish() bool { return strings.HasPrefix(os.Getenv("LANG"), "da") }
