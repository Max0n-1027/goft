package engine

import (
	"context"
	"errors"
	"io"
	"io/fs"
	"log/slog"
	"path"
	"path/filepath"
	"time"

	"github.com/cespare/xxhash/v2"

	"github.com/Max0n-1027/goft/internal/config"
	"github.com/Max0n-1027/goft/internal/fsys"
	"github.com/Max0n-1027/goft/internal/i18n"
	"github.com/Max0n-1027/goft/internal/logging"
	"github.com/Max0n-1027/goft/internal/postact"
	"github.com/Max0n-1027/goft/internal/verify"
)

// attempt transfers one file, trying again when the failure looks like
// something that could go differently next time.
//
// The connection is rebuilt between attempts. A dropped connection is the most
// likely reason to be here, and reusing the dead one would fail identically;
// the cost of reconnecting is small next to re-sending a file.
func (e *Engine) attempt(ctx context.Context, c *conn, t target, idx *destIndex) Result {
	for n := 1; ; n++ {
		res := e.tryOnce(ctx, c, t, idx, n)
		res.Attempts = n

		// A post-action failure is not a transfer failure: the file reached the
		// destination, and post-processing has already retried on its own.
		if res.Outcome != Failed || res.postActionFailed ||
			n >= e.cfg.Retry.MaxAttempts || !Retryable(res.Err) {
			return res
		}
		c.invalidate()
		if !e.pause(ctx, n, res.Err, "retrying transfer",
			logging.KeyEvent, logging.EventTransfer, logging.KeySrc, e.source(t.file.Path)) {
			return res
		}
	}
}

// tryOnce makes sure there is a connection and performs one transfer.
func (e *Engine) tryOnce(ctx context.Context, c *conn, t target, idx *destIndex, attempt int) Result {
	if err := c.ensure(); err != nil {
		return Result{
			Index: t.index, Total: t.total, Path: t.file.Path, Bytes: t.file.Size,
			Outcome: Failed, Err: err,
		}
	}
	e.removeLeftoversOf(ctx, c.dst, t.file.Path)
	return e.transfer(ctx, c, t, idx, attempt)
}

// retry calls do, over c's connections, until it succeeds, fails in a way
// another attempt would not change, or has been tried max_attempts times. The
// connections are rebuilt in between, and one that cannot be rebuilt is an
// attempt like any other. msg and attrs are for [Engine.pause].
func (e *Engine) retry(ctx context.Context, c *conn, do func() error, msg string, attrs ...any) error {
	for n := 1; ; n++ {
		err := c.ensure()
		if err == nil {
			err = do()
		}
		if err == nil || n >= e.cfg.Retry.MaxAttempts || !Retryable(err) {
			return err
		}
		c.invalidate()
		if !e.pause(ctx, n, err, msg, attrs...) {
			return err
		}
	}
}

// pause records why attempt failed, under msg and with attrs to say what it
// was about, and waits before the next one. It reports whether waiting
// completed rather than the run being stopped.
func (e *Engine) pause(ctx context.Context, attempt int, cause error, msg string, attrs ...any) bool {
	wait := e.cfg.Retry.Wait(attempt)
	e.log.Warn(msg, append(attrs,
		logging.KeyAttempt, attempt+1,
		"of", e.cfg.Retry.MaxAttempts,
		"retry_in_ms", wait.Milliseconds(),
		logging.KeyError, cause.Error())...)

	return sleep(ctx, wait)
}

// transfer handles one file end to end and never returns an error: a failure is
// reported as a [Result] so that the rest of the cycle carries on.
func (e *Engine) transfer(ctx context.Context, c *conn, t target, idx *destIndex, attempt int) Result {
	start := e.now()
	res := Result{Index: t.index, Total: t.total, Path: t.file.Path, Bytes: t.file.Size}
	finish := func(r Result) Result {
		r.Elapsed = e.now().Sub(start)
		return r
	}
	fail := func(err error) Result {
		res.Outcome, res.Err = Failed, err
		return finish(res)
	}

	if t.collidesWith != "" {
		// fs.ErrInvalid, like a name Windows cannot store: it is the name that
		// is the problem, and it would be the problem on every attempt.
		return fail(i18n.Errorf("%w: %s and %s differ only in case, which the destination does not distinguish, so neither is sent",
			fs.ErrInvalid, t.file.Path, t.collidesWith))
	}

	name := t.file.Path
	dir := fsys.Dir(name)
	base := path.Base(name)

	if err := e.step(ctx, name, "mkdir", func() error { return idx.ensureDir(ctx, c.dst, dir) }); err != nil {
		return fail(err)
	}

	switch decision, cmp, err := e.decideExisting(ctx, c, &t, idx, dir, base); {
	case err != nil:
		return fail(err)
	case decision == skipExisting:
		res.Outcome, res.Reason = Skipped, ReasonAlreadyExists
		return finish(res)
	case decision == skipUnchanged:
		// update needs post_action none, so there is nothing more to do.
		res.Outcome, res.Reason = Skipped, ReasonUnchanged
		return finish(res)
	case decision == skipIdentical:
		// Already there and byte for byte the same, so the transfer is complete
		// as far as the source is concerned. The digests that settled it are
		// recorded, because "not sent" needs its evidence as much as "sent".
		res.SrcHash, res.DstHash, res.Hashed = cmp.SrcHash, cmp.DstHash, cmp.Hashed
		if err := e.postAction(ctx, c, t); err != nil {
			res.postActionFailed = true
			return fail(err)
		}
		res.Outcome, res.Reason = Skipped, ReasonIdentical
		return finish(res)
	}

	// Taken here unless the comparison above has already read the source.
	if err := e.noteSource(ctx, c, &t); err != nil {
		return fail(err)
	}
	tmp := fsys.TempName(name, attempt)
	abandon := func(err error) Result {
		e.discard(ctx, c.dst, name, tmp)
		return fail(err)
	}

	sent, srcHash, err := e.upload(ctx, c, name, tmp)
	if err != nil {
		return abandon(err)
	}
	res.Bytes = sent
	res.SrcHash, res.Hashed = srcHash, e.cfg.Verify == config.VerifyHash

	// Verification compares what was read with what was written, so on its own
	// it cannot notice a source whose writer was still at work: both sides hold
	// the same bytes, just not one version of the file. What can is comparing
	// the size with the one the scan settled on, and the source as it is now
	// with how it was before it was read, which also catches a file rewritten
	// at the same size.
	if sent != t.file.Size {
		return abandon(i18n.Errorf("%w: %d bytes when it settled, %d read", ErrSourceChanged, t.file.Size, sent))
	}
	if err := e.step(ctx, name, "recheck", func() error { return e.sourceStill(ctx, c, t) }); err != nil {
		return abandon(err)
	}

	var dstHash uint64
	err = e.step(ctx, name, "verify", func() error {
		var err error
		dstHash, err = verify.Transferred(ctx, e.cfg.Verify, c.dst, tmp, sent, srcHash)
		return err
	})
	if err != nil {
		return abandon(err)
	}
	res.DstHash = dstHash

	if e.cfg.OnExists == config.OnExistsUpdate {
		// The copy takes the source's time, which is how the next cycle knows
		// it is unchanged without reading either file. It is set before the
		// rename, so the file never stands under its real name without it.
		err := e.step(ctx, name, "mtime", func() error {
			return c.dst.SetModTime(ctx, tmp, t.modTime)
		})
		if err != nil {
			return abandon(err)
		}
	}

	var skipped bool
	err = e.step(ctx, name, "rename", func() error {
		var err error
		skipped, err = e.publish(ctx, c.dst, name, attempt)
		return err
	})
	if err != nil {
		return abandon(err)
	}
	if skipped {
		e.discard(ctx, c.dst, name, tmp)
		res.Outcome, res.Reason = Skipped, ReasonAlreadyExists
		return finish(res)
	}

	// The file has arrived, so a failure from here on is not one to send it
	// again for: the source is left where it is.
	if err := e.postAction(ctx, c, t); err != nil {
		res.postActionFailed = true
		return fail(err)
	}

	res.Outcome = Success
	return finish(res)
}

// existingDecision is what to do about a destination file that is already
// there.
type existingDecision int

const (
	// proceed means transfer the file: either nothing is in the way, or what is
	// there differs from the source.
	proceed existingDecision = iota
	// skipExisting leaves an existing file alone without looking at it.
	skipExisting
	// skipIdentical means the destination already holds these bytes.
	skipIdentical
	// skipUnchanged means on_exists: update found the copy the same size and
	// modification time as the source.
	skipUnchanged
)

// decideExisting settles what to do about a name that is already taken.
//
// The answer comes from the listing taken at the start of the cycle rather than
// from a Stat per file, which is what keeps a directory of already-transferred
// files from costing a round trip each on every pass.
func (e *Engine) decideExisting(ctx context.Context, c *conn, t *target, idx *destIndex, dir, base string) (existingDecision, verify.Comparison, error) {
	if e.cfg.OnExists == config.OnExistsUpdate {
		return e.decideUpdate(ctx, c, t, idx)
	}
	have, exists := idx.lookup(dir, base)
	if !exists {
		return proceed, verify.Comparison{}, nil
	}
	if e.cfg.OnExists == config.OnExistsSkip {
		return skipExisting, verify.Comparison{}, nil
	}

	if err := e.noteSource(ctx, c, t); err != nil {
		return proceed, verify.Comparison{}, err
	}
	name := t.file.Path
	var cmp verify.Comparison
	err := e.step(ctx, name, "compare", func() error {
		var err error
		cmp, err = verify.Identical(ctx, e.cfg.Verify, c.src, name, t.file.Size, c.dst, name, have.Size)
		return err
	})
	switch {
	case err != nil:
		return proceed, cmp, err
	case cmp.Same:
		return skipIdentical, cmp, nil
	default:
		return proceed, cmp, nil
	}
}

// decideUpdate is decideExisting for on_exists: update.
//
// A file reaches a worker decided — compared before the transfers and found
// new or changed — unless that comparison could not be made. Then it is made
// here, where a failure is this file's alone.
func (e *Engine) decideUpdate(ctx context.Context, c *conn, t *target, idx *destIndex) (existingDecision, verify.Comparison, error) {
	if t.decided {
		return proceed, verify.Comparison{}, nil
	}
	var same bool
	err := e.step(ctx, t.file.Path, "compare", func() error {
		var err error
		same, err = e.compareUpdate(ctx, c.src, c.dst, idx, t)
		return err
	})
	switch {
	case err != nil:
		return proceed, verify.Comparison{}, err
	case same:
		return skipUnchanged, verify.Comparison{}, nil
	default:
		return proceed, verify.Comparison{}, nil
	}
}

// upload streams the file to its temporary name, hashing what it sends.
//
// The digest has to come from the bytes actually streamed. Reusing one computed
// while comparing against an existing file would verify what was read then, not
// what was sent now.
func (e *Engine) upload(ctx context.Context, c *conn, name, tmp string) (sent int64, srcHash uint64, err error) {
	err = e.step(ctx, name, "write", func() error {
		rc, err := c.src.Open(ctx, name)
		if err != nil {
			return err
		}
		defer rc.Close()

		var reader io.Reader = rc
		digest := xxhash.New()
		if e.cfg.Verify == config.VerifyHash {
			reader = io.TeeReader(rc, digest)
		}
		sent, err = c.dst.Write(ctx, tmp, reader)
		srcHash = digest.Sum64()
		return err
	})
	return sent, srcHash, err
}

// publish moves the verified temporary file of attempt onto its final name.
//
// The destination is checked once more here because the index is a snapshot
// taken at the start of the cycle: another process may have created the file in
// the meantime. Under on_exists: skip that file is left alone rather than
// silently overwritten, and publish reports it as skipped, leaving the
// temporary file to the caller.
func (e *Engine) publish(ctx context.Context, dst fsys.FS, name string, attempt int) (skipped bool, err error) {
	skip := e.cfg.OnExists == config.OnExistsSkip
	if skip {
		if taken, err := nameTaken(ctx, dst, name); err != nil || taken {
			return taken, err
		}
	}
	// Rename first: where the server replaces the target atomically there is
	// never a moment with no file at all, and nothing is spent on a Remove for
	// the common case of a name that is not taken.
	err = dst.Rename(ctx, fsys.TempName(name, attempt), name)
	switch {
	case err == nil:
		return false, nil
	case skip:
		// The name may have been taken since the look above. Whoever has it
		// keeps it.
		if taken, statErr := nameTaken(ctx, dst, name); statErr == nil && taken {
			return true, nil
		}
		return false, err
	default:
		return false, e.replace(ctx, dst, name, attempt, err)
	}
}

// nameTaken reports whether there is something at name.
func nameTaken(ctx context.Context, dst fsys.FS, name string) (bool, error) {
	_, err := dst.Stat(ctx, name)
	if errors.Is(err, fs.ErrNotExist) {
		return false, nil
	}
	return err == nil, err
}

// replace is publish for a server that refused the rename with refused, which
// may be because it does not rename onto a name that is taken.
//
// Such a server needs the old file removed first, and one that refuses for
// another reason, as when the account may not rename at all, would then be left
// with neither file. So the temporary file is renamed to a name that is free
// before anything is removed. A server that will not do that either keeps the
// old file, and refused is the failure. The name is the one the next attempt
// would write to, which nothing is using.
func (e *Engine) replace(ctx context.Context, dst fsys.FS, name string, attempt int, refused error) error {
	tmp, ready := fsys.TempName(name, attempt), fsys.TempName(name, attempt+1)
	err := dst.Rename(ctx, tmp, ready)
	if err != nil && dst.Remove(ctx, ready) == nil {
		// Not free after all: a run that was killed had left a file there.
		err = dst.Rename(ctx, tmp, ready)
	}
	if err != nil {
		return refused
	}

	// Both reasons are reported when the way cannot be cleared. The rename says
	// what was refused and the remove says why the way could not be cleared for
	// it, and on a destination the job has lost the rights to they are
	// different failures with the same wording. Reporting only the first sent
	// an operator looking at the wrong thing.
	//
	// Wrapping both also means [Retryable] sees both, so a permanent refusal to
	// remove settles it even where the rename alone would have been retried.
	// That is the wanted answer: this path is only reached on a server that
	// will not rename onto a name that is taken, and it would refuse the same
	// way on the next attempt.
	err = dst.Remove(ctx, name)
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		err = i18n.Errorf("%w (could not clear the destination first: %w)", refused, err)
	} else {
		err = dst.Rename(ctx, ready, name)
	}
	if err != nil {
		e.discard(ctx, dst, name, ready)
	}
	return err
}

// postAction tidies up the sending side once the file has arrived.
//
// It retries on its own rather than letting the caller repeat the transfer: the
// file is already at the destination, so re-sending it would achieve nothing.
// Before every attempt the source is looked at once more, so that a writer
// adding to it while the file was verified and published, or while the last
// attempt was waited out, is caught before its data goes with the source.
func (e *Engine) postAction(ctx context.Context, c *conn, t target) error {
	if !e.cfg.PostAction.ConsumesSource() {
		return nil
	}
	name := t.file.Path
	return e.retry(ctx, c, func() error {
		if err := e.step(ctx, name, "recheck", func() error { return e.sourceStill(ctx, c, t) }); err != nil {
			return err
		}
		return e.step(ctx, name, "postaction", func() error {
			return postact.Apply(ctx, e.cfg.PostAction, c.src, name, e.cfg.MoveTo)
		})
	}, "retrying transfer", logging.KeyEvent, logging.EventTransfer, logging.KeySrc, e.source(name))
}

// noteSource records in t how the source is before any of it is read, unless
// that is done, for [Engine.sourceStill] to compare with afterwards.
//
// Every look goes through Stat, so that their times are comparable on every
// protocol. A listing's are not: FTP's LIST is coarser than its MLST for the
// same unchanged file, and comparing the two would report a change that never
// happened.
//
// A job that leaves its source in place goes without the look where the server
// cannot answer, as an FTP server without MLST and SIZE cannot. One that will
// delete or move the source does not.
func (e *Engine) noteSource(ctx context.Context, c *conn, t *target) error {
	if t.before != nil {
		return nil
	}
	info, err := c.src.Stat(ctx, t.file.Path)
	switch {
	case err != nil && e.cfg.PostAction.ConsumesSource():
		return err
	case err != nil:
		return nil
	case info.Size != t.file.Size:
		return i18n.Errorf("%w: %d bytes when it settled, %d now", ErrSourceChanged, t.file.Size, info.Size)
	}
	t.before = &info
	return nil
}

// sourceStill confirms that the source is what it was when noteSource looked:
// the same size, last modified at the same time.
func (e *Engine) sourceStill(ctx context.Context, c *conn, t target) error {
	if t.before == nil {
		return nil
	}
	now, err := c.src.Stat(ctx, t.file.Path)
	switch {
	case err != nil && e.cfg.PostAction.ConsumesSource():
		return err
	case err != nil:
		return nil
	case now.Size != t.before.Size || !now.ModTime.Equal(t.before.ModTime):
		return i18n.Errorf("%w: %s before it was read, %s now", ErrSourceChanged, version(*t.before), version(now))
	}
	return nil
}

// version is what tells one version of a file from another, for a message. A
// server that gives no modification time leaves the size alone to go by.
func version(info fsys.FileInfo) i18n.Message {
	if info.ModTime.IsZero() {
		return i18n.Msg("%d bytes", info.Size)
	}
	return i18n.Msg("%d bytes modified at %s", info.Size, info.ModTime.Local().Format(time.RFC3339Nano))
}

// step runs one stage of a transfer, timing it for the debug breakdown.
func (e *Engine) step(ctx context.Context, name, stage string, fn func() error) error {
	if !e.log.Enabled(ctx, slog.LevelDebug) {
		return fn()
	}
	t0 := e.now()
	err := fn()
	attrs := []any{
		logging.KeyEvent, logging.EventTransfer,
		logging.KeyStep, stage,
		logging.KeySrc, e.source(name),
		logging.KeyDurationMS, e.now().Sub(t0).Milliseconds(),
	}
	if err != nil {
		attrs = append(attrs, logging.KeyError, err.Error())
	}
	e.log.Debug("step", attrs...)
	return err
}

// report folds a result into the summary, logs it and hands it to the console.
//
// Workers run in parallel, so this is serialised: callers of the engine get
// one result at a time, and the log line and console line for a file stay
// together.
func (e *Engine) report(ctx context.Context, c *Collector, r Result) {
	e.reportMu.Lock()
	defer e.reportMu.Unlock()

	c.Add(r)
	e.logResult(ctx, r)
	if e.opts.OnResult != nil {
		e.opts.OnResult(r)
	}
}

// logResult writes the transfer record for r.
func (e *Engine) logResult(ctx context.Context, r Result) {
	if !e.log.Enabled(ctx, r.Level()) {
		return
	}
	// Which parameters a transfer record carries is configuration; the level
	// only decides which records are written at all.
	attrs := []any{logging.KeyEvent, logging.EventTransfer}
	add := func(field string, value any) {
		if e.fields.Has(field) {
			attrs = append(attrs, field, value)
		}
	}

	add(logging.KeySrc, e.source(r.Path))
	add(logging.KeyDst, e.destination(r.Path))
	add(logging.KeyProtocol, string(e.cfg.Remote.Protocol))
	add(logging.KeyBytes, r.Bytes)
	add(logging.KeyDurationMS, r.Elapsed.Milliseconds())
	add(logging.KeyVerify, string(e.cfg.Verify))
	add(logging.KeyResult, string(r.Outcome))
	if r.Reason != "" {
		add(logging.KeyReason, string(r.Reason))
	}
	if r.Err != nil {
		add(logging.KeyError, r.Err.Error())
	}
	if r.Hashed {
		// The two digests are the evidence that the file arrived intact.
		add(logging.KeyHashSrc, verify.Format(r.SrcHash))
		add(logging.KeyHashDst, verify.Format(r.DstHash))
	}
	if r.Attempts > 1 {
		add(logging.KeyAttempt, r.Attempts)
	}
	if r.Outcome == Success {
		// Only a file that was actually read and written has a rate. On a skip
		// the bytes are the size of the file that stayed put and the elapsed
		// time is however long the decision took, so dividing one by the other
		// reported an untransferred file at millions of MiB/s.
		add(logging.KeyRateMiBs, r.RateMiBs())
	}

	e.log.Log(ctx, r.Level(), "transfer", attrs...)
}

// source and destination render a file's two ends in full.
//
// The engine works in paths relative to each root, which is what keeps it
// direction agnostic, but a log read weeks later has to say which file on which
// machine, so the records carry the whole location.
func (e *Engine) source(rel string) string {
	if e.cfg.Direction == config.DirRecv {
		return e.remotePath(rel)
	}
	return e.localPath(rel)
}

func (e *Engine) destination(rel string) string {
	if e.cfg.Direction == config.DirRecv {
		return e.localPath(rel)
	}
	return e.remotePath(rel)
}

func (e *Engine) localPath(rel string) string {
	return filepath.Join(e.cfg.Local.Path, filepath.FromSlash(rel))
}

func (e *Engine) remotePath(rel string) string {
	if e.cfg.Remote.IsLocal() {
		// The far side is a directory on this machine, so it is written the way
		// this machine writes paths.
		return filepath.Join(e.cfg.Remote.Path, filepath.FromSlash(rel))
	}
	return e.cfg.Remote.Describe() + "/" + rel
}
