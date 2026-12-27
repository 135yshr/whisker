package goenv

import "runtime"

// Exe is name as the name of a program this machine can run: Windows runs no
// file without .exe, and go build writes the file it is named.
func Exe(name string) string {
	if runtime.GOOS == "windows" {
		return name + ".exe"
	}
	return name
}
