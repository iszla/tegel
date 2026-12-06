package kit

import (
	"io/fs"
	"path"
)

// DirMode is the mode of directories written into a service: the usual
// one (the umask still applies), since the service's files are its own
// source, mounted into containers and shared like any other.
const DirMode fs.FileMode = 0o755

// FileMode is the mode of a file written into a service at slash path p:
// executable for shell scripts, else the usual 0644 (before the umask).
func FileMode(p string) fs.FileMode {
	if path.Ext(p) == ".sh" {
		return 0o755
	}
	return 0o644
}
