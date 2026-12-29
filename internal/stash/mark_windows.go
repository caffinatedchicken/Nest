package stash

import "os"

// mark tells Windows the file came from somebody else, so it warns before
// running it, as it does with downloads in a browser.
func mark(p string) {
	os.WriteFile(p+":Zone.Identifier", []byte("[ZoneTransfer]\r\nZoneId=3\r\n"), 0o644)
}
