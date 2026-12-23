//go:build linux || darwin || freebsd || netbsd || openbsd || dragonfly

package lock

import (
	"errors"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"testing"
)

func TestASymbolicLinkAtTheLockIsNotFollowed(t *testing.T) {
	dir := t.TempDir()
	victim := filepath.Join(t.TempDir(), "precious")
	if err := os.WriteFile(victim, []byte("keep me\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(victim, filepath.Join(dir, FileName("a", origin))); err != nil {
		t.Fatal(err)
	}
	if l, err := Acquire(dir, "a", origin); err == nil {
		l.Release()
		t.Fatal("Acquire took a lock through a symbolic link")
	}
	if b, _ := os.ReadFile(victim); string(b) != "keep me\n" {
		t.Errorf("the file the link pointed at was written: %q", b)
	}
}

func TestAHardLinkAtTheLockIsRefused(t *testing.T) {
	dir := t.TempDir()
	victim := filepath.Join(dir, "precious")
	if err := os.WriteFile(victim, []byte("keep me\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Link(victim, filepath.Join(dir, FileName("a", origin))); err != nil {
		t.Skipf("cannot make a hard link here: %v", err)
	}
	_, err := Acquire(dir, "a", origin)
	if err == nil || !strings.Contains(err.Error(), "hard links") {
		t.Fatalf("Acquire = %v, want a lock file with other names refused", err)
	}
	if b, _ := os.ReadFile(victim); string(b) != "keep me\n" {
		t.Errorf("the linked file was written: %q", b)
	}
}

func TestADirectoryAtTheLockIsRefused(t *testing.T) {
	dir := t.TempDir()
	if err := os.Mkdir(filepath.Join(dir, FileName("a", origin)), 0o700); err != nil {
		t.Fatal(err)
	}
	if _, err := Acquire(dir, "a", origin); err == nil {
		t.Fatal("Acquire took a directory for a lock file")
	}
}

func TestTheDefaultDirectoryIsThisAccountsOwn(t *testing.T) {
	tmp := t.TempDir()
	t.Setenv("TMPDIR", tmp)
	want := filepath.Join(tmp, "goft-"+strconv.Itoa(os.Geteuid()))

	dir, err := DefaultDir()
	if err != nil {
		t.Fatal(err)
	}
	if dir != want {
		t.Errorf("DefaultDir() = %s, want %s", dir, want)
	}
	fi, err := os.Stat(dir)
	if err != nil {
		t.Fatal(err)
	}
	if fi.Mode().Perm() != 0o700 {
		t.Errorf("mode = %v, want it closed to other accounts", fi.Mode().Perm())
	}
	// Asking again finds the same directory acceptable.
	if again, err := DefaultDir(); err != nil || again != dir {
		t.Errorf("DefaultDir() again = %s, %v", again, err)
	}
}

func TestTheDefaultDirectoryIsRefusedWhenOthersCouldWriteIt(t *testing.T) {
	tmp := t.TempDir()
	t.Setenv("TMPDIR", tmp)
	dir := filepath.Join(tmp, "goft-"+strconv.Itoa(os.Geteuid()))
	if err := os.Mkdir(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(dir, 0o777); err != nil {
		t.Fatal(err)
	}
	if _, err := DefaultDir(); err == nil || !strings.Contains(err.Error(), "service.lock_dir") {
		t.Errorf("DefaultDir() = %v, want a directory open to others refused", err)
	}
}

func TestTheDefaultDirectoryIsRefusedWhenItIsALink(t *testing.T) {
	tmp := t.TempDir()
	t.Setenv("TMPDIR", tmp)
	if err := os.Symlink(t.TempDir(), filepath.Join(tmp, "goft-"+strconv.Itoa(os.Geteuid()))); err != nil {
		t.Fatal(err)
	}
	if _, err := DefaultDir(); err == nil || !strings.Contains(err.Error(), "not a directory") {
		t.Errorf("DefaultDir() = %v, want a link in its place refused", err)
	}
}

func TestTheDefaultDirectoryCannotBeMadeUnderAFile(t *testing.T) {
	tmp := filepath.Join(t.TempDir(), "file")
	if err := os.WriteFile(tmp, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("TMPDIR", tmp)
	if _, err := DefaultDir(); err == nil {
		t.Error("DefaultDir() made a directory under a file")
	}
}

// modeOf is the permissions of the lock file of job a in dir.
func modeOf(t *testing.T, dir string) os.FileMode {
	t.Helper()
	fi, err := os.Stat(filepath.Join(dir, FileName("a", origin)))
	if err != nil {
		t.Fatal(err)
	}
	return fi.Mode().Perm()
}

func TestALockIsSharedWithTheGroupItsDirectoryIsSharedWith(t *testing.T) {
	// The file outlives the run that made it, so it has to be one the other
	// accounts can open: the service's lock kept everyone else from running
	// the job by hand, even with the service stopped.
	for _, tc := range []struct {
		dir, want os.FileMode
	}{
		{0o770, 0o660},
		{0o775, 0o660},
		{0o700, 0o600},
		{0o755, 0o600},
		// Open to everyone is not shared with a group.
		{0o777, 0o600},
	} {
		dir := t.TempDir()
		if err := os.Chmod(dir, tc.dir); err != nil {
			t.Fatal(err)
		}
		// Taken twice: by the run that makes the file, and by one that finds it
		// there, as made by a goft that did not share it.
		for range 2 {
			l, err := Acquire(dir, "a", origin)
			if err != nil {
				t.Fatal(err)
			}
			if err := l.Release(); err != nil {
				t.Fatal(err)
			}
			if got := modeOf(t, dir); got != tc.want {
				t.Errorf("in a directory with mode %v the lock has %v, want %v", tc.dir, got, tc.want)
			}
			if err := os.Chmod(filepath.Join(dir, FileName("a", origin)), 0o600); err != nil {
				t.Fatal(err)
			}
		}
	}
}

func TestALockInASharedDirectoryGetsItsGroup(t *testing.T) {
	groups, err := os.Getgroups()
	if err != nil {
		t.Fatal(err)
	}
	other := -1
	for _, g := range groups {
		if g != os.Getegid() {
			other = g
		}
	}
	if other < 0 {
		t.Skip("this account is in one group only")
	}
	dir := t.TempDir()
	if err := os.Chown(dir, -1, other); err != nil {
		t.Skipf("cannot give the directory to another group: %v", err)
	}
	if err := os.Chmod(dir, 0o770); err != nil {
		t.Fatal(err)
	}
	l, err := Acquire(dir, "a", origin)
	if err != nil {
		t.Fatal(err)
	}
	defer l.Release()
	fi, err := os.Stat(filepath.Join(dir, FileName("a", origin)))
	if err != nil {
		t.Fatal(err)
	}
	if gid := int(fi.Sys().(*syscall.Stat_t).Gid); gid != other || fi.Mode().Perm() != 0o660 {
		t.Errorf("the lock has group %d and mode %v, want group %d and 0660", gid, fi.Mode().Perm(), other)
	}
}

func TestALinkInASharedDirectoryIsNotOpenedToTheGroup(t *testing.T) {
	// Whoever may write to the directory can plant a link in it, and what the
	// link names must not have its permissions changed.
	dir := t.TempDir()
	if err := os.Chmod(dir, 0o770); err != nil {
		t.Fatal(err)
	}
	victim := filepath.Join(dir, "precious")
	if err := os.WriteFile(victim, []byte("keep me\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Link(victim, filepath.Join(dir, FileName("a", origin))); err != nil {
		t.Skipf("cannot make a hard link here: %v", err)
	}
	if _, err := Acquire(dir, "a", origin); err == nil {
		t.Fatal("Acquire took a lock file with another name")
	}
	if fi, err := os.Stat(victim); err != nil || fi.Mode().Perm() != 0o600 {
		t.Errorf("the linked file now has mode %v (%v), want 0600", fi.Mode().Perm(), err)
	}
}

func TestALockThatMayNotBeOpenedSaysWhatToDo(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("root may open any file")
	}
	// Standing in for a file of another account's: one this account may not
	// open either.
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, FileName("a", origin)), nil, 0); err != nil {
		t.Fatal(err)
	}
	_, err := Acquire(dir, "a", origin)
	if !errors.Is(err, os.ErrPermission) || !strings.Contains(err.Error(), "shared with a group") {
		t.Errorf("Acquire = %v, want it to say how accounts share the directory", err)
	}
}
