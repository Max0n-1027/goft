package engine

import (
	"cmp"
	"context"
	"errors"
	"io/fs"
	"log/slog"
	"path"
	"slices"
	"strings"
	"time"

	"github.com/Max0n-1027/goft/internal/config"
	"github.com/Max0n-1027/goft/internal/fsys"
	"github.com/Max0n-1027/goft/internal/i18n"
	"github.com/Max0n-1027/goft/internal/logging"
	"github.com/Max0n-1027/goft/internal/scan"
)

// mirrorPlan is what a cycle that keeps a copy in step with its source works
// out against the receiving side before anything is sent: which files are
// already up to date there, and what is there that the source no longer has.
//
// Deciding this first, rather than file by file as the transfers go, is what
// lets the plan, the console and a dry run show what will actually change
// instead of every file the source holds.
type mirrorPlan struct {
	// idx is the receiving side's listing, built when on_exists: update had
	// anything to compare. The transfers go on to use it.
	idx *destIndex
	// unchanged counts the files left out of the plan as up to date.
	unchanged int
	// deletes are the files delete_extraneous found that the source does not
	// have, and dirs the directories that leaves empty, deepest first.
	deletes []scan.File
	dirs    []string
	// unlisted is a directory on the receiving side that could not be listed,
	// so that what is extraneous there is not known and nothing is deleted.
	unlisted *scan.DirError
	// refused is set when there are more files to delete than max_delete
	// allows, so that none is deleted; recurring when the last cycle refused
	// the same number.
	refused   bool
	recurring bool
}

// pending reports whether the plan has deletions to carry out or to report.
// A refusal already reported is neither: it is the state the job was left in,
// not news.
func (m *mirrorPlan) pending() bool {
	if m == nil || (m.refused && m.recurring) {
		return false
	}
	return len(m.deletes) > 0 || len(m.dirs) > 0 || m.unlisted != nil
}

// mirrors reports whether the job compares the two sides before its plan is
// made: on_exists: update, delete_extraneous, or both.
func (e *Engine) mirrors() bool {
	return e.cfg.OnExists == config.OnExistsUpdate || e.cfg.DeleteExtraneous
}

// planMirror looks at the receiving side through c, opening its destination,
// and returns the targets that still need sending.
//
// The destination is only opened when there is something to look at: files
// to compare, or extraneous files to find.
func (e *Engine) planMirror(ctx context.Context, c *conn, tree scan.Tree, targets []target) (*mirrorPlan, []target, error) {
	m := &mirrorPlan{}
	var sendable []target
	for _, t := range targets {
		if !t.overSizeCap {
			sendable = append(sendable, t)
		}
	}
	update := e.cfg.OnExists == config.OnExistsUpdate && len(sendable) > 0
	if !update && !e.cfg.DeleteExtraneous {
		return m, targets, nil
	}

	dst, err := e.opts.NewDst(ctx)
	if err != nil {
		return nil, nil, err
	}
	c.dst = dst

	if update {
		if m.idx, err = buildDestIndex(ctx, dst, targetDirs(sendable)); err != nil {
			return nil, nil, err
		}
		if m.idx.caseInsensitive {
			markCaseCollisions(targets)
		}
		targets, m.unchanged = e.dropUnchanged(ctx, c, m.idx, targets)
	}

	if e.cfg.DeleteExtraneous {
		m.deletes, m.dirs, err = e.findExtraneous(ctx, dst, tree)
		if errors.As(err, &m.unlisted) && !e.opts.DryRun && refusedAccess(err) {
			// The files to send need not wait for this. A dry run has only
			// what it finds out to show for itself, so there it is an error.
			err = nil
		}
		if err != nil {
			return nil, nil, err
		}
		e.noteRefusal(m)
	}
	return m, targets, nil
}

// dropUnchanged takes out of targets the files whose copy is already the same
// size and modification time, and counts them.
//
// A file whose times could not be read here is kept, undecided: the worker
// that takes it compares it again, where a failure is reported against the
// file and retried when that could help, rather than failing the cycle.
func (e *Engine) dropUnchanged(ctx context.Context, c *conn, idx *destIndex, targets []target) ([]target, int) {
	kept := make([]target, 0, len(targets))
	unchanged := 0
	for _, t := range targets {
		if t.overSizeCap || t.collidesWith != "" {
			kept = append(kept, t)
			continue
		}
		same, err := e.compareUpdate(ctx, c.src, c.dst, idx, &t)
		switch {
		case err != nil:
			e.log.Debug("could not compare a file before the transfers; its worker will",
				logging.KeyEvent, logging.EventScan,
				logging.KeySrc, e.source(t.file.Path), logging.KeyError, err.Error())
			kept = append(kept, t)
		case same:
			unchanged++
			e.logResult(ctx, Result{
				Path: t.file.Path, Bytes: t.file.Size, Outcome: Skipped, Reason: ReasonUnchanged,
			})
		default:
			kept = append(kept, t)
		}
	}
	return kept, unchanged
}

// compareUpdate reports whether the receiving side already holds t as
// on_exists: update judges it: the same size, and the same modification time
// to the second.
//
// Along the way it settles the source's time, which the copy is given once
// sent, and marks t decided. Where a side's listing is not exact to the
// second, the time comes from Stat; see [fsys.FS.ListsExactTimes].
func (e *Engine) compareUpdate(ctx context.Context, src, dst fsys.FS, idx *destIndex, t *target) (bool, error) {
	name := t.file.Path
	if t.modTime.IsZero() {
		mt, err := exactModTime(ctx, src, name, t.file.ModTime)
		if err != nil {
			return false, err
		}
		t.modTime = mt
	}

	have, exists := idx.lookup(fsys.Dir(name), path.Base(name))
	if !exists || have.Size != t.file.Size {
		t.decided = true
		return false, nil
	}
	dstTime, err := exactModTime(ctx, dst, name, have.ModTime)
	if err != nil {
		return false, err
	}
	t.decided = true
	return sameModTime(t.modTime, dstTime), nil
}

// exactModTime is listed, or where f's listings are not exact to the second,
// the time Stat gives.
func exactModTime(ctx context.Context, f fsys.FS, name string, listed time.Time) (time.Time, error) {
	if f.ListsExactTimes() {
		return listed, nil
	}
	info, err := f.Stat(ctx, name)
	if err != nil {
		return time.Time{}, err
	}
	if info.ModTime.IsZero() {
		return time.Time{}, i18n.Errorf("%s gives no modification time for %s, which on_exists: update compares", f.Describe(), name)
	}
	return info.ModTime, nil
}

// sameModTime compares two modification times to the second, the finest
// every protocol carries: sftp and FTP's MDTM and MFMT count whole seconds, so
// a copy given a time to the nanosecond keeps only its second.
func sameModTime(a, b time.Time) bool { return a.Unix() == b.Unix() }

// findExtraneous walks the receiving side the way the scan walks the sending
// side, and returns the files there that the source does not have and the
// directories, deepest first, that deleting them leaves empty and the source
// does not have either.
//
// Walking with the job's own filters is what keeps everything else safe: a
// file the filters leave out was never the job's to delete, nor was anything
// under a directory Exclude prunes, and a directory holding something of that
// kind is never empty. goft's own temporary files are left out by every
// filter, so a transfer interrupted on an earlier run is not mistaken for a
// file of the destination's own.
//
// A name that is a symbolic link on the sending side, or anything else goft does
// not send, is one the source has: what is at or below it here stays. Whoever
// put a link in the place of a file did not delete the file.
//
// A destination that does not exist yet has nothing on it to delete. That is
// said only of the root: a directory below it was listed a moment ago, so a
// server that says it is not there is refusing to show it.
func (e *Engine) findExtraneous(ctx context.Context, dst fsys.FS, src scan.Tree) ([]scan.File, []string, error) {
	have, err := scan.Walk(ctx, dst, e.cfg.Recursive, e.filter)
	if err != nil {
		var unlisted *scan.DirError
		if errors.As(err, &unlisted) && unlisted.Dir == "" && errors.Is(err, fs.ErrNotExist) {
			return nil, nil, nil
		}
		return nil, nil, err
	}

	// A destination that folds case holds a.csv for a source's A.csv.
	key := func(p string) string { return p }
	if dst.CaseInsensitive() {
		key = strings.ToLower
	}
	srcFiles := make(map[string]bool, len(src.Files))
	for _, f := range src.Files {
		srcFiles[key(f.Path)] = true
	}
	srcDirs := make(map[string]bool, len(src.Dirs))
	for _, d := range src.Dirs {
		srcDirs[key(d)] = true
	}
	irregular := make(map[string]bool, len(src.Irregular))
	for _, p := range src.Irregular {
		irregular[key(p)] = true
	}
	kept := func(p string) bool {
		for ; p != ""; p = fsys.Dir(p) {
			if irregular[key(p)] {
				return true
			}
		}
		return false
	}

	var files []scan.File
	for _, f := range have.Files {
		if !srcFiles[key(f.Path)] && !kept(f.Path) {
			files = append(files, f)
		}
	}
	slices.SortFunc(files, func(a, b scan.File) int { return strings.Compare(a.Path, b.Path) })

	// A directory the source does not have holds nothing the source has, so
	// once its files are deleted it is empty unless something the walk left
	// out is in it or below it.
	blocked := map[string]bool{}
	for dir := range have.Others {
		for d := dir; d != ""; d = fsys.Dir(d) {
			blocked[d] = true
		}
	}
	var dirs []string
	for _, d := range have.Dirs {
		if !srcDirs[key(d)] && !blocked[d] && !kept(d) {
			dirs = append(dirs, d)
		}
	}
	sortDeepestFirst(dirs)
	return files, dirs, nil
}

// refusedAccess reports whether err is a server's answer that something is not
// there or not open to the job, rather than a failure to get an answer.
func refusedAccess(err error) bool {
	return errors.Is(err, fs.ErrNotExist) || errors.Is(err, fs.ErrPermission)
}

// sortDeepestFirst orders directories so that each comes before its parent,
// and otherwise by name.
func sortDeepestFirst(dirs []string) {
	slices.SortFunc(dirs, func(a, b string) int {
		return cmp.Or(
			cmp.Compare(len(fsys.Segments(b)), len(fsys.Segments(a))),
			strings.Compare(a, b),
		)
	})
}

// noteRefusal decides whether m has more files to delete than max_delete
// allows, and whether the last cycle already refused the same number.
//
// A refusal is reported loudly once and quietly while it stands, like a file
// over the size cap: a watching job would otherwise write the same error on
// every poll until someone dealt with it.
func (e *Engine) noteRefusal(m *mirrorPlan) {
	m.refused = e.cfg.MaxDelete > 0 && len(m.deletes) > e.cfg.MaxDelete
	if !m.refused {
		e.refused = 0
		return
	}
	m.recurring = e.refused == len(m.deletes)
	e.refused = len(m.deletes)
}

// deleteExtraneous carries out the deletions m planned, through c, and counts
// them into s.
//
// It runs once the transfers are done, so a destination keeps its old files
// until the new ones are in place. A file or directory that cannot be deleted
// is reported and the rest carry on; the next cycle finds it again. Only a
// run being stopped ends it early, and that comes back as the error.
func (e *Engine) deleteExtraneous(ctx context.Context, c *conn, m *mirrorPlan, s *Summary) error {
	if m.unlisted != nil {
		e.reportDeletion(ctx, s, Deletion{Path: m.unlisted.Dir, Dir: true, Err: i18n.Errorf(
			"nothing was deleted, because this directory could not be listed: %w", m.unlisted.Err)})
		return nil
	}
	if m.refused {
		s.DeleteRefused, s.DeleteLimit, s.RefusalRecurring = len(m.deletes), e.cfg.MaxDelete, m.recurring
		level := slog.LevelError
		if m.recurring {
			level = slog.LevelDebug
		}
		e.log.Log(ctx, level, "too many files to delete, so none was deleted",
			logging.KeyEvent, logging.EventDelete,
			"files", len(m.deletes), "max_delete", e.cfg.MaxDelete)
		return nil
	}

	for _, f := range m.deletes {
		if err := ctx.Err(); err != nil {
			return err
		}
		err := e.removeExtraneous(ctx, c, f.Path)
		e.reportDeletion(ctx, s, Deletion{Path: f.Path, Size: f.Size, Err: err})
	}
	for _, dir := range m.dirs {
		if err := ctx.Err(); err != nil {
			return err
		}
		// Something may have been written there since the walk, or a file
		// in it may have refused to go: either way it is not empty, and not
		// this cycle's to remove. One already gone needs nothing either.
		if err := c.ensure(); err == nil {
			entries, err := c.dst.List(ctx, dir)
			if errors.Is(err, fs.ErrNotExist) || (err == nil && len(entries) > 0) {
				continue
			}
		}
		err := e.removeExtraneous(ctx, c, dir)
		e.reportDeletion(ctx, s, Deletion{Path: dir, Dir: true, Err: err})
	}
	return nil
}

// removeExtraneous deletes name from the receiving side, trying again over a
// rebuilt connection while the failure is worth another go. One that is
// already gone has been deleted as far as anyone can tell.
func (e *Engine) removeExtraneous(ctx context.Context, c *conn, name string) error {
	return e.retry(ctx, c, func() error { return removeIfThere(ctx, c.dst, name) },
		"retrying delete", logging.KeyEvent, logging.EventDelete, logging.KeyDst, e.destination(name))
}

// reportDeletion folds one deletion into s, logs it and hands it to the
// console.
//
// A deletion record always carries where the file was and how it went, and a
// file's size: what log.fields selects is the content of a transfer record,
// and a record of something deleted that did not say what would be no record
// at all.
func (e *Engine) reportDeletion(ctx context.Context, s *Summary, d Deletion) {
	attrs := []any{logging.KeyEvent, logging.EventDelete, logging.KeyDst, e.destination(d.Path)}
	if d.Dir {
		attrs = append(attrs, "dir", true)
	} else {
		attrs = append(attrs, logging.KeyBytes, d.Size)
	}
	switch {
	case d.Err != nil:
		s.DeleteFailed++
		attrs = append(attrs, logging.KeyResult, string(Failed), logging.KeyError, d.Err.Error())
	case d.Dir:
		s.DeletedDirs++
		attrs = append(attrs, logging.KeyResult, string(Success))
	default:
		s.Deleted++
		attrs = append(attrs, logging.KeyResult, string(Success))
	}
	e.log.Log(ctx, d.Level(), "delete", attrs...)
	if e.opts.OnDelete != nil {
		e.opts.OnDelete(d)
	}
}

// sleep waits for d, and reports whether it did rather than the run being
// stopped.
func sleep(ctx context.Context, d time.Duration) bool {
	select {
	case <-ctx.Done():
		return false
	case <-time.After(d):
		return true
	}
}
