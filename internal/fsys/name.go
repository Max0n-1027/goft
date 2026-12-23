package fsys

import (
	"io/fs"
	"os"
	"path"
	"strings"

	"github.com/Max0n-1027/goft/internal/i18n"
)

// windowsDeviceNames are the names Windows reserves for devices. The name is
// reserved in every directory, and with any extension after it, so "aux" and
// "aux.csv" are equally unusable.
var windowsDeviceNames = map[string]bool{
	"CON": true, "PRN": true, "AUX": true, "NUL": true,
	"COM1": true, "COM2": true, "COM3": true, "COM4": true, "COM5": true,
	"COM6": true, "COM7": true, "COM8": true, "COM9": true,
	"LPT1": true, "LPT2": true, "LPT3": true, "LPT4": true, "LPT5": true,
	"LPT6": true, "LPT7": true, "LPT8": true, "LPT9": true,
}

// windowsForbiddenRunes cannot appear in a Windows file name at all. Refusing
// them here only improves the message: the platform rejects them anyway, with
// "The filename, directory name, or volume label syntax is incorrect".
const windowsForbiddenRunes = `*?"<>|`

// checkStorableName reports why goos could not hold a file under exactly the
// name given, or nil when it can. name is a slash separated path relative to
// the root, as every [FS] name is, and each element is judged on its own.
//
// The names worth refusing are the ones Windows accepts and then quietly turns
// into something else:
//
//   - A colon opens an NTFS alternate data stream, so a file the server calls
//     "2026:01.csv" is written into a hidden stream of an empty file called
//     "2026". Nothing that lists the directory — Explorer, dir, a backup, the
//     next goft cycle — can see it again.
//   - A trailing dot or space is dropped, so "report.csv." arrives as
//     "report.csv", and two files that differ only there collide.
//   - A reserved device name may resolve to the device rather than to a file.
//
// Each of these survives goft's own verification, because reading the file
// back applies the same reinterpretation that writing it did, and the digests
// therefore agree. A transfer that cannot be caught afterwards has to be
// refused before anything is written, which is what this is for.
//
// goos is a parameter rather than [runtime.GOOS] so that the Windows rules can
// be exercised from any platform.
//
// The error wraps [fs.ErrInvalid], so that the engine treats it as permanent:
// the name would be refused identically on every further attempt.
func checkStorableName(name, goos string) error {
	if goos != "windows" {
		return nil
	}
	for _, elem := range strings.Split(name, "/") {
		if why := windowsNameProblem(elem); !why.IsZero() {
			return i18n.Errorf("%q cannot be stored on windows: %s: %w", name, why, fs.ErrInvalid)
		}
	}
	return nil
}

// windowsNameProblem describes what is wrong with one path element, or returns
// an empty message when nothing is.
func windowsNameProblem(elem string) i18n.Message {
	// An empty element comes from a leading, trailing or doubled separator and
	// says nothing about the name itself; "." and ".." are the directory's own
	// entries rather than something being created.
	if elem == "" || elem == "." || elem == ".." {
		return i18n.Message{}
	}

	for _, r := range elem {
		switch {
		case r == ':':
			return i18n.Msg(`":" would open an NTFS alternate data stream rather than name a file`)
		case r == '\\':
			return i18n.Msg(`"\" separates directories here rather than being part of a name`)
		case strings.ContainsRune(windowsForbiddenRunes, r):
			return i18n.Msg("%q is not allowed in a file name", r)
		case r < 0x20:
			return i18n.Msg("the control character %U is not allowed in a file name", r)
		}
	}

	switch elem[len(elem)-1] {
	case '.':
		return i18n.Msg("a trailing dot is dropped, so the file would be stored under a different name")
	case ' ':
		return i18n.Msg("a trailing space is dropped, so the file would be stored under a different name")
	}

	if base, _, _ := strings.Cut(elem, "."); windowsDeviceNames[strings.ToUpper(base)] {
		return i18n.Msg("%q is a reserved device name, whatever extension follows it", base)
	}
	return i18n.Message{}
}

// joinRoot is the path on a server of name, given relative to root as every
// [FS] name is.
func joinRoot(root, name string) string {
	if name == "" {
		return root
	}
	return path.Join(root, name)
}

// checkListedName refuses a name from a server's listing that is not the name
// of something in the directory listed.
//
// The name becomes part of a path on the receiving side. One that holds a
// separator, or is the name of the directory above, would take a recv job out of
// local.path, to write wherever the account goft runs as may write. No server in
// order lists one, so the whole listing is refused rather than the one entry: a
// server that sends it is broken or hostile, and a listing with an entry left
// out would have delete_extraneous take the file for one the source lacks.
//
// A backslash is part of a name on every system but Windows, where
// [checkStorableName] refuses it before anything is written.
func checkListedName(name string) error {
	if name == "" || name == "." || name == ".." || strings.Contains(name, "/") {
		return i18n.Errorf("the server listed %q, which is not the name of a file in a directory; nothing it listed is used", name)
	}
	return nil
}

// entryOf is the listing entry for what a protocol describes the way the
// operating system does.
func entryOf(fi os.FileInfo) Entry {
	return Entry{
		Name:      fi.Name(),
		Size:      fi.Size(),
		ModTime:   fi.ModTime(),
		IsDir:     fi.IsDir(),
		IsRegular: fi.Mode().IsRegular(),
	}
}

// listedEntries are the entries of a server's listing, each checked to be one.
func listedEntries(infos []os.FileInfo) ([]Entry, error) {
	out := make([]Entry, 0, len(infos))
	for _, fi := range infos {
		if err := checkListedName(fi.Name()); err != nil {
			return nil, err
		}
		out = append(out, entryOf(fi))
	}
	return out, nil
}
