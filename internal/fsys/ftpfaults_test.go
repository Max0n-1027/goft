package fsys

import (
	"context"
	"errors"
	"io"
	"io/fs"
	"net/textproto"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/Max0n-1027/goft/internal/config"
	"github.com/Max0n-1027/goft/internal/ftptest"
	"github.com/Max0n-1027/goft/internal/sftptest"
)

// dialFaulty opens a connection to a server that goes wrong as faults says,
// over a fresh directory holding files.
func dialFaulty(t *testing.T, p ftptest.Plain, faults ftptest.Faults, files ...string) (FS, string) {
	t.Helper()
	root := t.TempDir()
	for _, name := range files {
		path := filepath.Join(root, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte("0123456789"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	f, err := NewRemote(context.Background(), ftptest.StartFaulty(t, root, p, faults))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { f.Close() })
	return f, root
}

func TestFTPRefusesANameThatWouldEndTheCommand(t *testing.T) {
	f, root := dialFaulty(t, ftptest.Plain{}, ftptest.Faults{}, "report.csv")
	ctx := context.Background()

	// Everything after the line break would be a command of its own, carried
	// out with the job's rights.
	const name = "a\r\nDELE report.csv\r\nNOOP"
	for op, do := range map[string]func() error{
		"List":        func() error { _, err := f.List(ctx, name); return err },
		"Stat":        func() error { _, err := f.Stat(ctx, name); return err },
		"Open":        func() error { _, err := f.Open(ctx, name); return err },
		"Write":       func() error { _, err := f.Write(ctx, name, strings.NewReader("x")); return err },
		"MkdirAll":    func() error { return f.MkdirAll(ctx, name) },
		"Rename from": func() error { return f.Rename(ctx, name, "b") },
		"Rename to":   func() error { return f.Rename(ctx, "report.csv", name) },
		"Remove":      func() error { return f.Remove(ctx, name) },
		"SetModTime":  func() error { return f.SetModTime(ctx, name, time.Now()) },
	} {
		if err := do(); !errors.Is(err, fs.ErrInvalid) {
			t.Errorf("%s = %v, want the name refused as fs.ErrInvalid", op, err)
		}
	}
	if _, err := os.Stat(filepath.Join(root, "report.csv")); err != nil {
		t.Errorf("a command inside a file name was carried out: %v", err)
	}
	// The connection is still in step: nothing was sent that it would answer.
	if _, err := f.Stat(ctx, "report.csv"); err != nil {
		t.Errorf("the connection is of no use afterwards: %v", err)
	}
}

func TestFTPReportsADeletionTheServerRefused(t *testing.T) {
	// 550 is the answer for a file that is not there and for one the job may
	// not delete, and only the second is a failure.
	for name, p := range map[string]ftptest.Plain{
		"with MLST":    {},
		"without MLST": {NoMLSx: true},
	} {
		t.Run(name, func(t *testing.T) {
			f, _ := dialFaulty(t, p, ftptest.Faults{RefuseRemove: true}, "kept.csv", "dir/x")
			ctx := context.Background()

			for _, target := range []string{"kept.csv", "dir"} {
				err := f.Remove(ctx, target)
				var reply *textproto.Error
				if err == nil || errors.Is(err, fs.ErrNotExist) || !errors.As(err, &reply) {
					t.Errorf("Remove(%s) = %v, want the server's refusal, since it is still there", target, err)
				}
			}
			if err := f.Remove(ctx, "absent.csv"); !errors.Is(err, fs.ErrNotExist) {
				t.Errorf("Remove of a missing file = %v, want fs.ErrNotExist", err)
			}
			if err := f.Remove(ctx, "absent/a.csv"); !errors.Is(err, fs.ErrNotExist) {
				t.Errorf("Remove below a missing directory = %v, want fs.ErrNotExist", err)
			}
		})
	}
}

func TestFTPReportsADownloadTheServerCutShort(t *testing.T) {
	// The data simply ends; that it ended early is in the reply after it.
	f, _ := dialFaulty(t, ftptest.Plain{}, ftptest.Faults{CutDownload: 4}, "a.csv")
	ctx := context.Background()

	rc, err := f.Open(ctx, "a.csv")
	if err != nil {
		t.Fatal(err)
	}
	body, err := io.ReadAll(rc)
	rc.Close()
	var reply *textproto.Error
	if !errors.As(err, &reply) {
		t.Fatalf("read %q, %v; want the server's reply reported as the end of the file is reached", body, err)
	}

	// The next one is whole, over the same connection.
	rc, err = f.Open(ctx, "a.csv")
	if err != nil {
		t.Fatal(err)
	}
	defer rc.Close()
	if body, err := io.ReadAll(rc); err != nil || string(body) != "0123456789" {
		t.Errorf("read %q, %v; want the whole file", body, err)
	}
}

func TestAListingNamesOnlyWhatIsInTheDirectory(t *testing.T) {
	// A name from a listing becomes part of a path on the receiving side.
	for _, name := range []string{"../../escaped", "sub/dir", "/etc/passwd"} {
		f, _ := dialFaulty(t, ftptest.Plain{}, ftptest.Faults{ListAs: map[string]string{"a.csv": name}}, "a.csv")
		if entries, err := f.List(context.Background(), ""); err == nil {
			t.Errorf("a server listing %q was believed: %+v", name, entries)
		}
	}
	for name, ok := range map[string]bool{
		"a.csv": true, "..a": true, "a..": true, "...": true, `a\b`: true, "a\nb": true,
		"": false, ".": false, "..": false, "/": false, "a/b": false, "../a": false,
	} {
		if err := checkListedName(name); (err == nil) != ok {
			t.Errorf("checkListedName(%q) = %v, want accepted: %v", name, err, ok)
		}
	}
}

func TestFTPListingMayNameTheDirectoryItself(t *testing.T) {
	// RFC 3659 lets MLSD list the directory and its parent among the entries,
	// by their paths.
	f, root := dialFaulty(t, ftptest.Plain{}, ftptest.Faults{ListAs: map[string]string{"self": "/data"}}, "a.csv")
	if err := os.Mkdir(filepath.Join(root, "self"), 0o755); err != nil {
		t.Fatal(err)
	}
	entries, err := f.List(context.Background(), "")
	if err != nil || len(entries) != 1 || entries[0].Name != "a.csv" {
		t.Errorf("List() = %+v, %v; want a.csv alone", entries, err)
	}
}

func TestAStalledServerDoesNotHoldUpClosing(t *testing.T) {
	for name, start := range map[string]func(*testing.T) config.Remote{
		"sftp": func(t *testing.T) config.Remote { return sftptest.Start(t, t.TempDir()) },
		"ftp":  func(t *testing.T) config.Remote { return ftptest.Start(t, t.TempDir()) },
	} {
		t.Run(name, func(t *testing.T) {
			r, proxy := throughProxy(t, start(t), 0)
			f, err := NewRemote(context.Background(), r)
			if err != nil {
				t.Fatal(err)
			}
			if _, err := f.List(context.Background(), ""); err != nil {
				t.Fatal(err)
			}
			// Nothing is under way when the server goes silent, so nothing but
			// closing the connection is there to notice.
			proxy.Freeze()
			_ = within(t, f.Close)
		})
	}
}
