package engine

import (
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"path/filepath"
	"testing"

	"github.com/Max0n-1027/goft/internal/fsys"
)

// wantNoTemporaries fails the test if one of goft's temporary files is left at
// the destination.
func (h *harness) wantNoTemporaries() {
	h.t.Helper()
	err := filepath.WalkDir(h.dstDir, func(path string, _ fs.DirEntry, err error) error {
		if err == nil && fsys.IsTempName(path) {
			h.t.Errorf("%s was left at the destination", filepath.Base(path))
		}
		return err
	})
	if err != nil {
		h.t.Fatal(err)
	}
}

// link is one connection to the destination. When it goes down part way
// through a Write, what was written stays and every later call on it fails, as
// on a connection that was lost.
type link struct {
	fsys.FS
	// downAfter is how many bytes of a Write arrive before the link goes down;
	// negative means it stays up.
	downAfter int64
	down      bool
}

var errLinkDown = errors.New("connection reset by peer")

func (l *link) Write(ctx context.Context, name string, r io.Reader) (int64, error) {
	if l.down {
		return 0, errLinkDown
	}
	if l.downAfter < 0 {
		return l.FS.Write(ctx, name, r)
	}
	n, err := l.FS.Write(ctx, name, io.LimitReader(r, l.downAfter))
	if err == nil {
		l.down, err = true, errLinkDown
	}
	return n, err
}

func (l *link) Remove(ctx context.Context, name string) error {
	if l.down {
		return errLinkDown
	}
	return l.FS.Remove(ctx, name)
}

// links hands out one connection after another, each going down after the
// number of bytes given for it, and those after the last staying up.
func (h *harness) links(downAfter ...int64) func(*Options) {
	return func(o *Options) {
		o.NewDst = func(context.Context) (fsys.FS, error) {
			l := &link{FS: h.dst, downAfter: -1}
			if len(downAfter) > 0 {
				l.downAfter, downAfter = downAfter[0], downAfter[1:]
			}
			return l, nil
		}
	}
}

func TestARetryRemovesWhatALostConnectionLeft(t *testing.T) {
	h := withRetry(newHarness(t), 3)
	h.write(h.srcDir, "a.dat", "0123456789")

	s := cycle(t, h.engine(&recorder{}, h.src, h.dst, h.links(4, 6)))

	if s.Succeeded != 1 {
		t.Fatalf("summary = %+v, want the third attempt to carry the file", s)
	}
	if got := h.read(h.dstDir, "a.dat"); got != "0123456789" {
		t.Errorf("destination = %q, want the whole file", got)
	}
	h.wantNoTemporaries()
}

func TestAFileGivenUpOnLeavesNothingBehind(t *testing.T) {
	h := withRetry(newHarness(t), 2)
	h.write(h.srcDir, "a.dat", "0123456789")

	s := cycle(t, h.engine(&recorder{}, h.src, h.dst, h.links(4, 6)))

	if s.Failed != 1 {
		t.Fatalf("summary = %+v, want the file given up on", s)
	}
	h.wantNoTemporaries()
}

func TestATemporaryFileThatStaysIsWarnedAbout(t *testing.T) {
	for _, tc := range []struct {
		name string
		err  error
		// again is whether a later cycle should try to remove it.
		again bool
	}{
		{"refused", fmt.Errorf("unlink: %w", fs.ErrPermission), false},
		{"unreachable", errLinkDown, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			h := newHarness(t)
			h.write(h.srcDir, "a.dat", "0123456789")
			h.dst.FailOp(fsys.OpRemove, tc.err)
			rec := &recorder{}
			e := h.engine(rec, h.src, h.dst, h.links(4))

			cycle(t, e)

			warned := 0
			for _, r := range rec.records(t) {
				if r["msg"] == "could not remove temporary file" {
					warned++
				}
			}
			if warned != 1 {
				t.Errorf("warned %d times, want once", warned)
			}

			// The next cycle sends the file, and has reached the server again.
			before := h.dst.Count(fsys.OpRemove)
			h.dst.FailOpTimes(fsys.OpRemove, nil, 0)
			if s := cycle(t, e); s.Succeeded != 1 {
				t.Fatalf("second cycle = %+v, want the file sent", s)
			}
			if tried := h.dst.Count(fsys.OpRemove) > before; tried != tc.again {
				t.Errorf("a later cycle tried again: %v, want %v", tried, tc.again)
			}
			h.wantNoTemporaries()
		})
	}
}
