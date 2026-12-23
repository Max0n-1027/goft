package engine

import (
	"bytes"
	"context"
	"errors"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/Max0n-1027/goft/internal/config"
	"github.com/Max0n-1027/goft/internal/fsys"
)

// appendOnOpen appends to a file on the sending side whenever the wrapped FS
// opens something, standing in for a writer that is still at work. Which FS it
// wraps decides when the change lands: the source's Open is the read for the
// transfer, the destination's is the read back for verification.
type appendOnOpen struct {
	fsys.FS
	path string
}

func (a appendOnOpen) Open(ctx context.Context, name string) (io.ReadCloser, error) {
	f, err := os.OpenFile(a.path, os.O_APPEND|os.O_WRONLY, 0)
	if err != nil {
		return nil, err
	}
	if _, err := f.WriteString("a line written after the file had settled\n"); err != nil {
		f.Close()
		return nil, err
	}
	if err := f.Close(); err != nil {
		return nil, err
	}
	return a.FS.Open(ctx, name)
}

func runWith(t *testing.T, h *harness, src, dst fsys.FS) {
	t.Helper()
	h.results = nil
	e := New(Options{
		Job:      h.cfg,
		NewSrc:   func(context.Context) (fsys.FS, error) { return src, nil },
		NewDst:   func(context.Context) (fsys.FS, error) { return dst, nil },
		Logger:   slog.New(slog.NewJSONHandler(io.Discard, nil)),
		Single:   true,
		OnResult: func(r Result) { h.results = append(h.results, r) },
	})
	if _, err := e.RunOnce(context.Background()); err != nil {
		t.Fatalf("RunOnce: %v", err)
	}
}

func TestASourceThatGrowsBeforeItIsReadIsNotPublished(t *testing.T) {
	// The file settled, then its writer carried on. What was read is no longer
	// the file that settled, so it must not appear under the real name, where
	// a consumer would take it for complete.
	h := newHarness(t)
	h.cfg.PostAction = config.PostDelete
	h.cfg.Retry.MaxAttempts = 3
	h.write(h.srcDir, "invoice.csv", "id,amount\n")
	src := appendOnOpen{FS: h.src, path: filepath.Join(h.srcDir, "invoice.csv")}

	runWith(t, h, src, h.dst)

	r := h.result("invoice.csv")
	if r.Outcome != Failed || !errors.Is(r.Err, ErrSourceChanged) {
		t.Fatalf("result = %+v, want a failure for a source that changed", r)
	}
	// Retrying at once would find the writer still at work; the next cycle's
	// settling is what decides when the file is ready.
	if r.Attempts != 1 {
		t.Errorf("attempts = %d, want 1", r.Attempts)
	}
	if h.exists(h.dstDir, "invoice.csv") || h.exists(h.dstDir, "invoice.csv"+fsys.TempSuffix) {
		t.Error("nothing should have been left at the destination")
	}
	if !h.exists(h.srcDir, "invoice.csv") {
		t.Error("the source must not be deleted")
	}
}

func TestASourceThatGrowsAfterItWasSentIsNotDeleted(t *testing.T) {
	// The bytes that were sent arrived intact and verified, but the writer
	// appended more while that was happening. Deleting the source now would
	// throw away data that never reached the destination.
	h := newHarness(t)
	h.cfg.PostAction = config.PostDelete
	h.write(h.srcDir, "invoice.csv", "id,amount\n")
	dst := appendOnOpen{FS: h.dst, path: filepath.Join(h.srcDir, "invoice.csv")}

	runWith(t, h, h.src, dst)

	r := h.result("invoice.csv")
	if r.Outcome != Failed || !errors.Is(r.Err, ErrSourceChanged) {
		t.Fatalf("result = %+v, want a failure for a source that changed", r)
	}
	if r.Attempts != 1 {
		t.Errorf("attempts = %d, want 1: the file is not sent again", r.Attempts)
	}
	if !h.exists(h.srcDir, "invoice.csv") {
		t.Fatal("the source was deleted with data in it that was never sent")
	}
}

func TestASourceThatChangesAfterComparingIsNotDeleted(t *testing.T) {
	// on_exists: overwrite found the destination identical, which makes the
	// source eligible for its post-transfer action. It grew in the meantime,
	// so the comparison no longer describes it.
	h := newHarness(t)
	h.cfg.OnExists = config.OnExistsOverwrite
	h.cfg.PostAction = config.PostDelete
	h.write(h.srcDir, "invoice.csv", "id,amount\n")
	h.write(h.dstDir, "invoice.csv", "id,amount\n")
	dst := appendOnOpen{FS: h.dst, path: filepath.Join(h.srcDir, "invoice.csv")}

	runWith(t, h, h.src, dst)

	if r := h.result("invoice.csv"); !errors.Is(r.Err, ErrSourceChanged) {
		t.Fatalf("result = %+v, want a failure for a source that changed", r)
	}
	if !h.exists(h.srcDir, "invoice.csv") {
		t.Fatal("the source was deleted after changing")
	}
}

func TestAnUnchangedSourceIsStillDeleted(t *testing.T) {
	h := newHarness(t)
	h.cfg.PostAction = config.PostDelete
	h.write(h.srcDir, "invoice.csv", "id,amount\n")

	if s := h.run(); s.Succeeded != 1 {
		t.Fatalf("summary = %+v, want the file transferred", s)
	}
	if h.exists(h.srcDir, "invoice.csv") {
		t.Error("the source should have been deleted")
	}
}

// rewriteOnOpen has another program rewrite the file on the sending side, to
// the same size, while what Open returns is read: after the first half when it
// wraps the source, and before the read when it wraps the destination.
type rewriteOnOpen struct {
	fsys.FS
	path, body string
	half       int64
}

func (o rewriteOnOpen) Open(ctx context.Context, name string) (io.ReadCloser, error) {
	rc, err := o.FS.Open(ctx, name)
	if err != nil {
		return nil, err
	}
	first, err := io.ReadAll(io.LimitReader(rc, o.half))
	if err != nil {
		return nil, err
	}
	if err := os.WriteFile(o.path, []byte(o.body), 0o600); err != nil {
		return nil, err
	}
	return struct {
		io.Reader
		io.Closer
	}{io.MultiReader(bytes.NewReader(first), rc), rc}, nil
}

func TestASourceRewrittenAtTheSameSizeIsNotPublished(t *testing.T) {
	// Half of one version and half of the next is a file nobody wrote, and it
	// has exactly the size it should have.
	for _, action := range []config.PostAction{config.PostDelete, config.PostNone} {
		t.Run(string(action), func(t *testing.T) {
			h := newHarness(t)
			h.cfg.PostAction = action
			h.write(h.srcDir, "fixed.dat", "AAAAAAAA")
			h.chtimes(h.srcDir, "fixed.dat", past)
			src := rewriteOnOpen{FS: h.src, path: filepath.Join(h.srcDir, "fixed.dat"), body: "BBBBBBBB", half: 4}

			runWith(t, h, src, h.dst)

			if r := h.result("fixed.dat"); r.Outcome != Failed || !errors.Is(r.Err, ErrSourceChanged) {
				t.Errorf("result = %+v, want a failure for a source that changed", r)
			}
			if h.exists(h.dstDir, "fixed.dat") {
				t.Errorf("published %q", h.read(h.dstDir, "fixed.dat"))
			}
			if !h.exists(h.srcDir, "fixed.dat") {
				t.Error("the source must not be deleted")
			}
			h.wantNoTemporaries()
		})
	}
}

func TestASourceRewrittenAtTheSameSizeOnceSentIsNotDeleted(t *testing.T) {
	// The read back for verification is when the other program strikes: once
	// with nothing at the destination, and once while an identical file there
	// is compared.
	for _, there := range []bool{false, true} {
		h := newHarness(t)
		h.cfg.OnExists = config.OnExistsOverwrite
		h.cfg.PostAction = config.PostDelete
		h.write(h.srcDir, "fixed.dat", "AAAAAAAA")
		h.chtimes(h.srcDir, "fixed.dat", past)
		if there {
			h.write(h.dstDir, "fixed.dat", "AAAAAAAA")
		}
		dst := rewriteOnOpen{FS: h.dst, path: filepath.Join(h.srcDir, "fixed.dat"), body: "BBBBBBBB"}

		runWith(t, h, h.src, dst)

		if r := h.result("fixed.dat"); r.Outcome != Failed || !errors.Is(r.Err, ErrSourceChanged) {
			t.Errorf("already there %v: result = %+v, want a failure for a source that changed", there, r)
		}
		if !h.exists(h.srcDir, "fixed.dat") {
			t.Errorf("already there %v: the source was deleted with data that was never sent", there)
		}
	}
}

func TestAServerThatCannotDescribeAFileStillSendsIt(t *testing.T) {
	// FTP has servers without MLST or SIZE. A job that leaves its source where
	// it is loses nothing it would need the look for.
	h := newHarness(t)
	h.write(h.srcDir, "a.csv", "id\n")
	h.src.FailOp(fsys.OpStat, errors.New("502 command not implemented"))

	runWith(t, h, h.src, h.dst)
	if r := h.result("a.csv"); r.Outcome != Success {
		t.Errorf("result = %+v, want the file sent all the same", r)
	}

	// One that deletes it does: without the look, nothing says that what is
	// deleted is what was sent.
	h.cfg.PostAction = config.PostDelete
	h.write(h.srcDir, "b.csv", "id\n")
	runWith(t, h, h.src, h.dst)
	if r := h.result("b.csv"); r.Outcome != Failed || !h.exists(h.srcDir, "b.csv") {
		t.Errorf("result = %+v, want a failure and the source kept", r)
	}
}

// timeless is a server that does not say when a file was modified.
type timeless struct{ fsys.FS }

func (s timeless) Stat(ctx context.Context, name string) (fsys.FileInfo, error) {
	info, err := s.FS.Stat(ctx, name)
	info.ModTime = time.Time{}
	return info, err
}

func TestAChangeIsFoundBySizeWhereTheServerGivesNoTime(t *testing.T) {
	h := newHarness(t)
	h.cfg.PostAction = config.PostDelete
	h.write(h.srcDir, "log.csv", "one\n")
	dst := rewriteOnOpen{FS: h.dst, path: filepath.Join(h.srcDir, "log.csv"), body: "one\ntwo\n"}

	runWith(t, h, timeless{h.src}, dst)

	r := h.result("log.csv")
	if r.Outcome != Failed || !errors.Is(r.Err, ErrSourceChanged) {
		t.Fatalf("result = %+v, want a failure for a source that changed", r)
	}
	if want := "4 bytes before it was read, 8 bytes now"; !strings.Contains(r.Err.Error(), want) {
		t.Errorf("the error is %q, want it to contain %q", r.Err, want)
	}
	if !h.exists(h.srcDir, "log.csv") {
		t.Error("the source was deleted with data that was never sent")
	}
}
