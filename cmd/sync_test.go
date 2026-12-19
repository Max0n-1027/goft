package cmd

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/Max0n-1027/goft/internal/config"
	"github.com/Max0n-1027/goft/internal/engine"
	"github.com/Max0n-1027/goft/internal/fsys"
	"github.com/Max0n-1027/goft/internal/ftptest"
)

func TestALocalPairKeptInStep(t *testing.T) {
	p := newLocalPair(t, "on_exists: update\ndelete_extraneous: true\nmax_delete: 10\n")
	p.write(p.src, "a.csv", "one")
	p.write(p.src, "sub/b.csv", "two")
	p.write(p.dst, "sub/old.csv", "gone from the source")
	p.write(p.dst, "gone/x.csv", "a directory gone from the source")

	if code := p.send("--no-console"); code != 0 {
		t.Fatalf("exit code = %d, want 0", code)
	}
	for _, gone := range []string{"sub/old.csv", "gone"} {
		if _, err := os.Stat(filepath.Join(p.dst, filepath.FromSlash(gone))); !errors.Is(err, fs.ErrNotExist) {
			t.Errorf("%s is still at the destination", gone)
		}
	}

	// A change of the same size, a second later: the time is what tells.
	p.write(p.src, "a.csv", "ONE")
	later := time.Now().Add(time.Hour)
	if err := os.Chtimes(filepath.Join(p.src, "a.csv"), later, later); err != nil {
		t.Fatal(err)
	}
	if code := p.send("--no-console"); code != 0 {
		t.Fatalf("second run exit code = %d, want 0", code)
	}
	if got := p.read(p.dst, "a.csv"); got != "ONE" {
		t.Errorf("a.csv = %q, want the changed content", got)
	}
}

func TestALocalPairThatWouldDeleteTooMuchFails(t *testing.T) {
	p := newLocalPair(t, "delete_extraneous: true\nmax_delete: 1\n")
	p.write(p.dst, "a.csv", "x")
	p.write(p.dst, "b.csv", "x")

	if code := p.send("--no-console"); code != 1 {
		t.Errorf("exit code = %d, want 1: the deletions the job asked for did not happen", code)
	}
	for _, name := range []string{"a.csv", "b.csv"} {
		if p.read(p.dst, name) != "x" {
			t.Errorf("%s changed", name)
		}
	}
}

func TestCompletedStatusNamesEveryProblem(t *testing.T) {
	j := &config.Job{Name: "mirror"}
	if code, err := completedStatus(j, engine.Summary{Succeeded: 3, Deleted: 2}); code != 0 || err != nil {
		t.Errorf("completedStatus = %d, %v, want a clean run accepted", code, err)
	}

	code, err := completedStatus(j, engine.Summary{Failed: 1, DeleteFailed: 2, DeleteRefused: 30, DeleteLimit: 10})
	if code != 1 || err == nil {
		t.Fatalf("completedStatus = %d, %v, want the run failed", code, err)
	}
	for _, want := range []string{
		`job "mirror": 1 file(s) failed`,
		`job "mirror": 2 file(s) or directories could not be deleted`,
		`job "mirror": 30 file(s) not deleted, more than max_delete 10 allows`,
	} {
		if !strings.Contains(err.Error(), want) {
			t.Errorf("error = %q, want it to say %q", err, want)
		}
	}
}

func TestTestCommandChecksThatAnUpdateJobCanSetTimes(t *testing.T) {
	p := newLocalPair(t, "on_exists: update\n")
	out, code := testOutput(t, p.cfgPath)
	if code != 0 || !strings.Contains(out, "send (times)") || !strings.Contains(out, "modification times are kept") {
		t.Errorf("exit %d, want the times probed and found kept:\n%s", code, out)
	}
	entries, err := os.ReadDir(p.dst)
	if err != nil || len(entries) != 0 {
		t.Errorf("destination holds %v (%v), want the probe file gone", entries, err)
	}

	// A job that does not compare times is not asked about them.
	p = newLocalPair(t, "")
	if out, _ := testOutput(t, p.cfgPath); strings.Contains(out, "send (times)") {
		t.Errorf("a job that does not compare times had them probed:\n%s", out)
	}
}

// timesFS is a destination that sets, keeps or reports times wrongly in one
// of the ways probeModTime is there to find.
type timesFS struct {
	fsys.FS
	setErr, statErr, removeErr error
	shift                      time.Duration
}

func (f timesFS) SetModTime(ctx context.Context, name string, t time.Time) error {
	if f.setErr != nil {
		return f.setErr
	}
	return f.FS.SetModTime(ctx, name, t.Add(f.shift))
}

func (f timesFS) Stat(ctx context.Context, name string) (fsys.FileInfo, error) {
	if f.statErr != nil {
		return fsys.FileInfo{}, f.statErr
	}
	return f.FS.Stat(ctx, name)
}

func (f timesFS) Remove(ctx context.Context, name string) error {
	if f.removeErr != nil {
		return f.removeErr
	}
	return f.FS.Remove(ctx, name)
}

func TestProbeModTimeFindsAServerThatLosesTimes(t *testing.T) {
	for _, tc := range []struct {
		name   string
		fs     func(fsys.FS) fsys.FS
		ok     bool
		detail string
	}{
		{"keeps them", func(l fsys.FS) fsys.FS { return l }, true, "modification times are kept"},
		{"cannot set them", func(l fsys.FS) fsys.FS {
			return timesFS{FS: l, setErr: errors.ErrUnsupported}
		}, false, "unsupported"},
		{"cannot read them back", func(l fsys.FS) fsys.FS {
			return timesFS{FS: l, statErr: errors.New("stat refused")}
		}, false, "stat refused"},
		{"keeps them in another zone", func(l fsys.FS) fsys.FS {
			return timesFS{FS: l, shift: 9 * time.Hour}
		}, false, "set 2001-02-03T04:05:06Z, read back 2001-02-03T13:05:06Z"},
		{"leaves the probe behind", func(l fsys.FS) fsys.FS {
			return timesFS{FS: l, removeErr: fs.ErrPermission}
		}, true, "probe file left behind"},
		{"cannot be written to", func(l fsys.FS) fsys.FS {
			e := fsys.NewErrFS(l)
			e.FailOp(fsys.OpWrite, fs.ErrPermission)
			return e
		}, false, "permission denied"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			dir := t.TempDir()
			var details []string
			report := func(check, detail, status string) {
				if check != checkTimes {
					t.Errorf("reported under %q, want %q", check, checkTimes)
				}
				details = append(details, detail+" "+status)
			}
			ok := probeModTime(context.Background(), tc.fs(fsys.NewLocal(dir)), report)
			if ok != tc.ok || len(details) != 1 || !strings.Contains(details[0], tc.detail) {
				t.Errorf("probeModTime = %v, reported %q: want %v and %q", ok, details, tc.ok, tc.detail)
			}
		})
	}
}

// newFTPScenario is newScenario's setup with an ftp server in place of the
// sftp one, leaving out what p says.
func newFTPScenario(t *testing.T, p ftptest.Plain, extra string) *scenario {
	t.Helper()
	s := &scenario{t: t, localDir: t.TempDir(), remoteDir: t.TempDir()}
	remote := ftptest.StartPlain(t, s.remoteDir, p)
	body := fmt.Sprintf(`
name: e2e
local:
  path: %s
remote:
  protocol: ftp
  host: %s
  port: %d
  user: %s
  password: %s
  path: /
  use_netrc: false
stable_duration: 0s
log:
  level: info
%s
`, s.localDir, remote.Host, remote.Port, remote.User, string(remote.Password), extra)
	s.cfgPath = filepath.Join(t.TempDir(), "goft.yaml")
	if err := os.WriteFile(s.cfgPath, []byte(jobYAML(body)), 0o600); err != nil {
		t.Fatal(err)
	}
	return s
}

// TestEveryProtocolKeepsACopyInStep runs a job keeping a copy in step both
// ways over each server, and checks the three things it rests on: a copy is
// given the source's time, a copy with that time is left alone, and a source
// with another time is sent again.
func TestEveryProtocolKeepsACopyInStep(t *testing.T) {
	const extra = "on_exists: update\ndelete_extraneous: true\nrecursive: true"
	for _, tc := range []struct {
		name string
		new  func(t *testing.T) *scenario
	}{
		{"sftp", func(t *testing.T) *scenario { return newScenario(t, extra) }},
		{"ftp with MLSD", func(t *testing.T) *scenario { return newFTPScenario(t, ftptest.Plain{}, extra) }},
		{"ftp without MLSD", func(t *testing.T) *scenario {
			return newFTPScenario(t, ftptest.Plain{NoMLSx: true}, extra)
		}},
	} {
		for _, dir := range []string{"send", "recv"} {
			t.Run(tc.name+"/"+dir, func(t *testing.T) {
				s := tc.new(t)
				src, dst, run := s.localDir, s.remoteDir, s.send
				if dir == "recv" {
					src, dst, run = s.remoteDir, s.localDir, s.recv
				}
				write := func(root, name, body string, mt time.Time) {
					p := filepath.Join(root, filepath.FromSlash(name))
					if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
						t.Fatal(err)
					}
					if err := os.WriteFile(p, []byte(body), 0o600); err != nil {
						t.Fatal(err)
					}
					if err := os.Chtimes(p, mt, mt); err != nil {
						t.Fatal(err)
					}
				}
				read := func(root, name string) string {
					b, err := os.ReadFile(filepath.Join(root, filepath.FromSlash(name)))
					if err != nil {
						t.Fatal(err)
					}
					return string(b)
				}
				// Within the last few minutes, where a LIST without MLSD
				// shows the minute and no second.
				mt := time.Now().Add(-2 * time.Minute).Truncate(time.Second).Add(17 * time.Second)
				write(src, "a.csv", "one", mt)
				write(src, "sub/b.csv", "two", mt)
				write(dst, "gone/old.csv", "not at the source", mt)

				if code := run("--no-console"); code != 0 {
					t.Fatalf("first run exit code = %d, want 0", code)
				}
				for _, name := range []string{"a.csv", "sub/b.csv"} {
					fi, err := os.Stat(filepath.Join(dst, filepath.FromSlash(name)))
					if err != nil || fi.ModTime().Unix() != mt.Unix() {
						t.Fatalf("%s: %v, dated %v: want it there with the source's time %v", name, err, fi, mt)
					}
				}
				if _, err := os.Stat(filepath.Join(dst, "gone")); !errors.Is(err, fs.ErrNotExist) {
					t.Errorf("gone/ is still at the destination: %v", err)
				}

				// The copy's content changes behind goft's back, its size and
				// time kept: a quick check cannot see it, and leaves it alone.
				write(dst, "a.csv", "ONE", mt)
				// The source changes by a few seconds, within the minute a
				// listing without MLSD shows.
				write(src, "sub/b.csv", "TWO", mt.Add(3*time.Second))
				if code := run("--no-console"); code != 0 {
					t.Fatalf("second run exit code = %d, want 0", code)
				}
				if got := read(dst, "a.csv"); got != "ONE" {
					t.Errorf("a.csv = %q: a copy with the source's size and time was sent again", got)
				}
				if got := read(dst, "sub/b.csv"); got != "TWO" {
					t.Errorf("sub/b.csv = %q, want the change three seconds later sent", got)
				}
			})
		}
	}
}

func TestAnFTPServerThatCannotSetTimesFailsAnUpdateSend(t *testing.T) {
	s := newFTPScenario(t, ftptest.Plain{NoMLSx: true, NoMFMT: true}, "on_exists: update")
	s.writeLocal("a.csv", "one")
	if code := s.send("--no-console"); code != 1 {
		t.Errorf("exit code = %d, want 1: the copy could not be given the source's time", code)
	}
	if entries, _ := os.ReadDir(s.remoteDir); len(entries) != 0 {
		t.Errorf("remote holds %v, want nothing left behind", entries)
	}
	out, code := testOutput(t, s.cfgPath)
	if code != 2 || !strings.Contains(out, "send (times)") || !strings.Contains(out, "NG") {
		t.Errorf("exit %d, want goft test to find it out:\n%s", code, out)
	}
	// Receiving sets times here, where it always can.
	s.writeRemote("b.csv", "two")
	if code := s.recv("--no-console"); code != 0 {
		t.Errorf("recv exit code = %d, want 0", code)
	}
}
