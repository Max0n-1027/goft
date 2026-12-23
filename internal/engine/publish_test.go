package engine

import (
	"context"
	"errors"
	"io/fs"
	"net/textproto"
	"testing"

	"github.com/Max0n-1027/goft/internal/config"
	"github.com/Max0n-1027/goft/internal/fsys"
)

// strictRename is a server with rules of its own about renaming: one that never
// renames onto a name that is taken, or one the account may not rename on at
// all.
type strictRename struct {
	fsys.FS
	never bool
	// refused counts the renames it turned down.
	refused *int
}

func (s strictRename) Rename(ctx context.Context, from, to string) error {
	if s.never {
		*s.refused++
		return &textproto.Error{Code: 553, Msg: "rename not permitted"}
	}
	if _, err := s.FS.Stat(ctx, to); err == nil {
		*s.refused++
		return &textproto.Error{Code: 553, Msg: "file exists"}
	}
	return s.FS.Rename(ctx, from, to)
}

func TestAServerThatNeverRenamesOntoATakenNameIsClearedFirst(t *testing.T) {
	h := newHarness(t)
	h.cfg.OnExists = config.OnExistsOverwrite
	h.write(h.srcDir, "a.csv", "new")
	h.write(h.dstDir, "a.csv", "old")
	// What a run killed at the wrong moment left under the name the file waits
	// under is no reason to fail.
	h.write(h.dstDir, fsys.TempName("a.csv", 2), "left behind")
	refused := 0

	runWith(t, h, h.src, strictRename{FS: h.dst, refused: &refused})

	if r := h.result("a.csv"); r.Outcome != Success {
		t.Fatalf("result = %+v, want the file published", r)
	}
	if got := h.read(h.dstDir, "a.csv"); got != "new" {
		t.Errorf("destination = %q, want it overwritten", got)
	}
	if refused == 0 {
		t.Error("the server never refused a rename, so nothing was tested")
	}
	h.wantNoTemporaries()
}

func TestAServerThatNeverRenamesKeepsTheOldFile(t *testing.T) {
	// The old file used to be deleted to make way for a rename that was then
	// refused for the same reason as the first, leaving nothing at all.
	for _, onExists := range []config.OnExists{config.OnExistsOverwrite, config.OnExistsUpdate} {
		t.Run(string(onExists), func(t *testing.T) {
			h := newHarness(t)
			h.cfg.OnExists = onExists
			h.write(h.srcDir, "a.csv", "new and longer")
			h.write(h.dstDir, "a.csv", "old")
			refused := 0

			runWith(t, h, h.src, strictRename{FS: h.dst, never: true, refused: &refused})

			if r := h.result("a.csv"); r.Outcome != Failed {
				t.Fatalf("result = %+v, want the refusal reported", r)
			}
			if !h.exists(h.dstDir, "a.csv") || h.read(h.dstDir, "a.csv") != "old" {
				t.Error("the file that was there is gone, with nothing in its place")
			}
			h.wantNoTemporaries()
		})
	}
}

func TestSkipNeverClearsAFileThatAppearsAtTheLastMoment(t *testing.T) {
	// Another sender takes the name between goft's last look and its rename,
	// which the server then refuses.
	h := newHarness(t)
	h.write(h.srcDir, "a.csv", "ours")
	looks := 0
	h.dst.OverrideStat("a.csv", func() (fsys.FileInfo, error) {
		looks++
		if looks == 1 {
			h.write(h.dstDir, "a.csv", "theirs")
			return fsys.FileInfo{}, fs.ErrNotExist
		}
		return fsys.FileInfo{Size: 6}, nil
	})
	refused := 0

	runWith(t, h, h.src, strictRename{FS: h.dst, refused: &refused})

	if r := h.result("a.csv"); r.Outcome != Skipped || r.Reason != ReasonAlreadyExists {
		t.Errorf("result = %+v, want it skipped as already there", r)
	}
	if got := h.read(h.dstDir, "a.csv"); got != "theirs" {
		t.Errorf("destination = %q, want the other sender's file left alone", got)
	}
	h.wantNoTemporaries()
}

func TestSkipReportsARenameRefusedForAnotherReason(t *testing.T) {
	h := newHarness(t)
	h.write(h.srcDir, "a.csv", "ours")
	refused := 0

	runWith(t, h, h.src, strictRename{FS: h.dst, never: true, refused: &refused})

	var reply *textproto.Error
	if r := h.result("a.csv"); r.Outcome != Failed || !errors.As(r.Err, &reply) {
		t.Errorf("result = %+v, want the server's refusal", r)
	}
	h.wantNoTemporaries()
}

func TestAFileThatCannotTakeItsNameOnceClearedIsReported(t *testing.T) {
	h := newHarness(t)
	h.cfg.OnExists = config.OnExistsOverwrite
	h.write(h.srcDir, "a.csv", "new")
	h.write(h.dstDir, "a.csv", "old")
	gone := errors.New("the volume went away")
	dst := &renameFails{FS: h.dst, on: map[int]error{1: errors.New("destination exists"), 3: gone}}

	runWith(t, h, h.src, dst)

	if r := h.result("a.csv"); r.Outcome != Failed || !errors.Is(r.Err, gone) {
		t.Errorf("result = %+v, want the last rename's failure", r)
	}
	h.wantNoTemporaries()
}

// renameFails fails the renames numbered in on, counting from 1.
type renameFails struct {
	fsys.FS
	n  int
	on map[int]error
}

func (r *renameFails) Rename(ctx context.Context, from, to string) error {
	r.n++
	if err := r.on[r.n]; err != nil {
		return err
	}
	return r.FS.Rename(ctx, from, to)
}
