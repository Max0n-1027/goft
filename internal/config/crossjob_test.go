package config

import (
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// mirrorInto is a recv job that keeps dir a copy of a directory on a server.
func mirrorInto(name, dir string) *Job {
	j := validJob(dir)
	j.Name, j.Direction = name, DirRecv
	j.Remote.Path = "/" + name
	j.DeleteExtraneous, j.MaxDelete = true, 100
	return j
}

// wantRefused checks that jobs are refused for a reason containing want, or
// accepted when want is empty.
func wantRefused(t *testing.T, what, want string, jobs ...*Job) {
	t.Helper()
	err := Validate(configOf(jobs...))
	switch {
	case want == "" && err != nil:
		t.Errorf("%s: Validate() = %v, want it accepted", what, err)
	case want != "" && (err == nil || !strings.Contains(err.Error(), want)):
		t.Errorf("%s: Validate() = %v, want it refused for %q", what, err, want)
	}
}

func TestValidateRefusesAnArchiveAnotherJobClears(t *testing.T) {
	dir := t.TempDir()
	down := mirrorInto("down", dir)
	up := validJob(t.TempDir())
	up.Name, up.PostAction = "up", PostMove

	const want = `job "up" moves what it has sent to`
	up.MoveTo = dir
	wantRefused(t, "the same directory", want, up, down)
	up.MoveTo = filepath.Dir(dir)
	wantRefused(t, "the directory above", want, up, down)

	// A walk that does not go there deletes nothing there.
	up.MoveTo = filepath.Join(dir, "sent")
	wantRefused(t, "below, without recursion", "", up, down)
	down.Recursive = true
	wantRefused(t, "below, with recursion", want, up, down)
	down.Exclude = []string{"sen*"}
	wantRefused(t, "below, excluded", "", up, down)

	up.MoveTo = dir
	down.Enabled = false
	wantRefused(t, "a job the service does not run", "", up, down)
	down.Enabled, down.DeleteExtraneous, down.MaxDelete = true, false, 0
	wantRefused(t, "a job that deletes nothing", "", up, down)
}

func TestValidateRefusesALogAJobWouldDelete(t *testing.T) {
	const want = "is among the files job"
	dir := t.TempDir()

	down := mirrorInto("down", dir)
	down.Log.Path = filepath.Join(dir, "down.log")
	wantRefused(t, "its own log", want, down)
	down.Enabled = false
	wantRefused(t, "its own log, when run by hand", want, down)
	down.Enabled = true

	down.Exclude = []string{"*.log"}
	wantRefused(t, "excluded", "", down)
	down.Exclude, down.Include = nil, []string{"*.csv"}
	wantRefused(t, "not included", "", down)
	down.Include = nil

	down.Log.Path = filepath.Join(dir, "logs", "down.log")
	wantRefused(t, "below, without recursion", "", down)
	down.Recursive = true
	wantRefused(t, "below, with recursion", want, down)
	down.Exclude = []string{"logs"}
	wantRefused(t, "in an excluded directory", "", down)

	// The files a log is rotated into are the job's to lose as well.
	down.Exclude = []string{"down.log"}
	down.Log.Path = filepath.Join(dir, "down.log")
	wantRefused(t, "its backups", want, down)
	down.Exclude = []string{"down.log", "down-*.log"}
	wantRefused(t, "nothing left of it", "", down)
	down.Log.Compress = true
	wantRefused(t, "its compressed backups", want, down)

	// Another job's log, and the service's.
	down.Log = Log{Level: "info", Rotation: RotationSize}
	down.Exclude = nil
	other := validJob(t.TempDir())
	other.Name, other.Log.Path = "other", filepath.Join(dir, "other.log")
	wantRefused(t, "another job's log", want, down, other)
	cfg := configOf(down)
	cfg.Service.Log.Path = filepath.Join(dir, "goft.log")
	if err := Validate(cfg); err == nil || !strings.Contains(err.Error(), want) {
		t.Errorf("Validate() = %v, want the service's log found", err)
	}
}

func TestValidateRefusesSendingAwayALogInUse(t *testing.T) {
	const want = "is among the files job"
	dir := t.TempDir()
	up := validJob(dir)
	up.Log.Path = filepath.Join(dir, "goft.log")
	wantRefused(t, "a job that leaves its source", "", up)
	for _, action := range []PostAction{PostDelete, PostMove} {
		up.PostAction, up.MoveTo = action, t.TempDir()
		wantRefused(t, string(action), want, up)
	}

	// Sending the files a log was rotated into, and deleting them here, is
	// what a job may well be for. The one being written is not.
	up.Include = []string{"goft-*.log"}
	wantRefused(t, "backups", "", up)
	up.Log.Rotation = RotationDaily
	wantRefused(t, "a dated log", want, up)
	up.Exclude = []string{filepath.Base(up.Log.File(time.Now()))}
	wantRefused(t, "earlier dated logs", "", up)

	// On a server there is nothing goft keeps a log in.
	up.Direction, up.PostAction, up.Exclude = DirRecv, PostDelete, nil
	wantRefused(t, "deleting on the server", "", up)
}

func TestTheFileALogIsWrittenTo(t *testing.T) {
	now := time.Date(2026, time.March, 4, 5, 6, 7, 0, time.UTC)
	for rotation, want := range map[Rotation]string{
		RotationSize:    "jobs.log",
		RotationDaily:   "jobs-2026-03-04.log",
		RotationMonthly: "jobs-2026-03.log",
	} {
		l := Log{Path: filepath.Join("logs", "jobs.log"), Rotation: rotation}
		if got := l.File(now); got != filepath.Join("logs", want) {
			t.Errorf("%s: File() = %s, want logs/%s", rotation, got, want)
		}
	}
}

func TestLocationsAreComparedAsTheServerTellsNamesApart(t *testing.T) {
	// SMB does not distinguish case, so /Upload and /upload are one directory
	// and the second job deletes everything the first one sends.
	const want = "both write to"
	yes, no := true, false
	for _, tc := range []struct {
		name     string
		protocol Protocol
		declared *bool
		want     string
	}{
		{"smb", ProtocolSMB, nil, want},
		{"smb said to tell case apart", ProtocolSMB, &no, ""},
		{"sftp", ProtocolSFTP, nil, ""},
		{"sftp said not to", ProtocolSFTP, &yes, want},
	} {
		a, b := validJob(t.TempDir()), validJob(t.TempDir())
		a.Name, b.Name = "a", "b"
		for _, j := range []*Job{a, b} {
			j.Remote.Protocol, j.Remote.CaseInsensitive = tc.protocol, tc.declared
			if tc.protocol == ProtocolSMB {
				j.Remote.Share = "share"
			}
		}
		a.Remote.Path, b.Remote.Path = "/Upload/Invoice", "/upload"
		b.DeleteExtraneous, b.MaxDelete = true, 10
		wantRefused(t, tc.name, tc.want, a, b)

		// Said by one of the jobs, it holds for the server.
		if tc.want != "" {
			a.Remote.CaseInsensitive = nil
			wantRefused(t, tc.name+", by one job", tc.want, a, b)
		}
	}

	// The place is reported as it was written.
	a, b := mirrorInto("a", t.TempDir()), mirrorInto("b", t.TempDir())
	for _, j := range []*Job{a, b} {
		j.Direction, j.Remote.Protocol, j.Remote.Share, j.Remote.Path = DirSend, ProtocolSMB, "S", "/Upload"
	}
	wantRefused(t, "spelling", "smb://example:445/s/Upload", a, b)
}
