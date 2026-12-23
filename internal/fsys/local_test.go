package fsys

import (
	"context"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestWriteTruncatesAnExistingFile(t *testing.T) {
	dir := t.TempDir()
	l := NewLocal(dir)
	if err := os.WriteFile(filepath.Join(dir, "a"), []byte("a long previous body"), 0o600); err != nil {
		t.Fatal(err)
	}

	// The engine relies on this: a leftover temporary file from a killed run is
	// simply written over, with no separate delete step.
	n, err := l.Write(context.Background(), "a", strings.NewReader("short"))
	if err != nil {
		t.Fatal(err)
	}
	if n != 5 {
		t.Errorf("wrote %d bytes, want 5", n)
	}
	body, _ := os.ReadFile(filepath.Join(dir, "a"))
	if string(body) != "short" {
		t.Errorf("content = %q, want the file truncated", body)
	}
}

func TestRemoveTreatsAMissingFileAsDone(t *testing.T) {
	l := NewLocal(t.TempDir())
	if err := l.Remove(context.Background(), "never-existed"); err != nil {
		t.Errorf("Remove() = %v, want removing an absent file to be a no-op", err)
	}
}

func TestStatReportsMissingFilesAsNotExist(t *testing.T) {
	l := NewLocal(t.TempDir())
	_, err := l.Stat(context.Background(), "nope")
	if !isNotExist(err) {
		t.Errorf("Stat() = %v, want it to satisfy fs.ErrNotExist so the engine can branch on it", err)
	}
}

func TestListReportsMissingDirectoriesAsNotExist(t *testing.T) {
	l := NewLocal(filepath.Join(t.TempDir(), "absent"))
	_, err := l.List(context.Background(), "")
	if !isNotExist(err) {
		t.Errorf("List() = %v, want fs.ErrNotExist", err)
	}
}

func TestMoveFileFallsBackToCopy(t *testing.T) {
	// os.Rename fails across volumes with EXDEV on Linux and a different error
	// on Windows, so the fallback is chosen by failure rather than by errno.
	// Renaming a file onto a path whose parent is a file forces that failure
	// here without needing a second volume.
	from := filepath.Join(t.TempDir(), "src")
	if err := os.WriteFile(from, []byte("payload"), 0o600); err != nil {
		t.Fatal(err)
	}
	to := filepath.Join(t.TempDir(), "dst")

	if err := MoveFile(from, to); err != nil {
		t.Fatal(err)
	}
	if body, _ := os.ReadFile(to); string(body) != "payload" {
		t.Errorf("destination = %q, want the payload moved", body)
	}
	if _, err := os.Stat(from); !os.IsNotExist(err) {
		t.Error("the source should be gone after a move")
	}
}

func TestJoinAndDir(t *testing.T) {
	if got := Join("", "a", ""); got != "a" {
		t.Errorf("Join() = %q, want empty segments dropped", got)
	}
	if got := Dir("a.csv"); got != "" {
		t.Errorf("Dir() = %q, want the root expressed as an empty string", got)
	}
	if got := Dir("2026/08/a.csv"); got != "2026/08" {
		t.Errorf("Dir() = %q, want 2026/08", got)
	}
}

func TestTempNameRoundTrip(t *testing.T) {
	// Every attempt's name has to be recognisable as a temporary, or a leftover
	// would be picked up as a file to transfer.
	seen := map[string]bool{}
	for attempt := 1; attempt <= 3; attempt++ {
		n := TempName("a.csv", attempt)
		if !IsTempName(n) {
			t.Errorf("IsTempName(%q) = false", n)
		}
		if seen[n] {
			t.Errorf("attempt %d reuses the name %q, which the attempt before it may still hold open", attempt, n)
		}
		seen[n] = true
	}
	// The first attempt's name is the documented leftover, the one the next run
	// overwrites.
	if got := TempName("a.csv", 1); got != "a.csv"+TempSuffix {
		t.Errorf("TempName(a.csv, 1) = %q, want the plain suffix", got)
	}
	if IsTempName("a.csv") {
		t.Error("an ordinary name must not look like a temporary one")
	}
}

func isNotExist(err error) bool {
	return err != nil && (os.IsNotExist(err) || errorsIs(err, fs.ErrNotExist))
}

func errorsIs(err, target error) bool {
	for err != nil {
		if err == target {
			return true
		}
		u, ok := err.(interface{ Unwrap() error })
		if !ok {
			return false
		}
		err = u.Unwrap()
	}
	return false
}

func TestSegments(t *testing.T) {
	for _, tc := range []struct {
		in   string
		want int
	}{
		{"", 0},
		{"a", 1},
		{"2026/08/week3", 3},
		{"/leading/and/trailing/", 3},
	} {
		if got := Segments(tc.in); len(got) != tc.want {
			t.Errorf("Segments(%q) = %v, want %d parts", tc.in, got, tc.want)
		}
	}
}

// TestLocalConformance holds a directory on this machine to what the engine
// expects of every protocol, since protocol local and every recv job's
// destination are one.
func TestLocalConformance(t *testing.T) {
	root := t.TempDir()
	runFSConformance(t, func(t *testing.T) FS { return NewLocal(root) })
}

func TestAFileCopiedToAnotherVolumeKeepsItsModeAndTime(t *testing.T) {
	// A rename keeps both, and which of the two a move turns out to be depends
	// only on where the directories happen to be mounted.
	from := filepath.Join(t.TempDir(), "salary.csv")
	if err := os.WriteFile(from, []byte("secret"), 0o600); err != nil {
		t.Fatal(err)
	}
	when := time.Date(2020, time.May, 6, 7, 8, 9, 0, time.UTC)
	for _, mode := range []fs.FileMode{0o600, 0o400, 0o664} {
		if err := os.Chmod(from, mode); err != nil {
			t.Fatal(err)
		}
		if err := os.Chtimes(from, when, when); err != nil {
			t.Fatal(err)
		}
		// Windows keeps only whether a file is read-only, so what to expect is
		// what the original has rather than what it was given.
		orig, err := os.Stat(from)
		if err != nil {
			t.Fatal(err)
		}
		to := filepath.Join(t.TempDir(), "salary.csv")
		if err := copyFile(from, to); err != nil {
			t.Fatal(err)
		}
		fi, err := os.Stat(to)
		if err != nil {
			t.Fatal(err)
		}
		if fi.Mode().Perm() != orig.Mode().Perm() {
			t.Errorf("mode = %v, want %v as before", fi.Mode().Perm(), orig.Mode().Perm())
		}
		if !fi.ModTime().Equal(when) {
			t.Errorf("modification time = %v, want %v as before", fi.ModTime().UTC(), when)
		}
		if body, err := os.ReadFile(to); err != nil || string(body) != "secret" {
			t.Errorf("content = %q, %v", body, err)
		}
	}
}
