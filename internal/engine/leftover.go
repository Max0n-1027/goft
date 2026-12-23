package engine

import (
	"context"
	"errors"
	"io/fs"
	"maps"
	"slices"
	"sync"

	"github.com/Max0n-1027/goft/internal/fsys"
	"github.com/Max0n-1027/goft/internal/logging"
)

// leftovers are the temporary files that could not be removed when their
// transfer failed, because the connection it failed on was gone.
//
// Nothing else would ever remove one. The next attempt writes under another
// name, and once that has carried the file, no later cycle has a reason to use
// the first name again: a part of a file, however large, would stay at the
// destination for good.
type leftovers struct {
	mu sync.Mutex
	// files is keyed by the temporary name.
	files map[string]leftover
}

type leftover struct {
	// file is the name the temporary file was for.
	file string
	// err is why it could not be removed.
	err error
}

func (l *leftovers) add(tmp string, f leftover) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.files == nil {
		l.files = map[string]leftover{}
	}
	l.files[tmp] = f
}

func (l *leftovers) forget(tmp string) {
	l.mu.Lock()
	defer l.mu.Unlock()
	delete(l.files, tmp)
}

// all is a copy, so that files can be forgotten while it is gone through.
func (l *leftovers) all() map[string]leftover {
	l.mu.Lock()
	defer l.mu.Unlock()
	return maps.Clone(l.files)
}

// discard removes a temporary file written for file. A failure is not the
// caller's concern, which has a result already: it is put off until there is a
// new connection when that may help, and otherwise recorded.
func (e *Engine) discard(ctx context.Context, dst fsys.FS, file, tmp string) {
	switch err := removeIfThere(ctx, dst, tmp); {
	case err == nil:
		e.left.forget(tmp)
	case Retryable(err):
		e.left.add(tmp, leftover{file: file, err: err})
	default:
		e.warnLeftover(tmp, err)
	}
}

// removeLeftoversOf removes what earlier attempts at file left, before the next
// one needs the room. It is for the worker that has the file: what is left of
// others may be under a name that is in use again.
func (e *Engine) removeLeftoversOf(ctx context.Context, dst fsys.FS, file string) {
	for tmp, l := range e.left.all() {
		if l.file == file && removeIfThere(ctx, dst, tmp) == nil {
			e.left.forget(tmp)
		}
	}
}

// removeLeftovers removes everything that is left, over a new connection, once
// no worker is running. What cannot be removed now is recorded, and tried again
// by the next cycle that transfers something, unless trying again is no use.
func (e *Engine) removeLeftovers(ctx context.Context, c *conn) {
	left := e.left.all()
	if len(left) == 0 {
		return
	}
	c.invalidate()
	connected := c.ensure() == nil
	for _, tmp := range slices.Sorted(maps.Keys(left)) {
		err := left[tmp].err
		if connected {
			err = removeIfThere(ctx, c.dst, tmp)
		}
		if err != nil {
			e.warnLeftover(tmp, err)
		}
		if !Retryable(err) {
			e.left.forget(tmp)
		}
	}
}

func (e *Engine) warnLeftover(tmp string, err error) {
	e.log.Warn("could not remove temporary file",
		logging.KeyEvent, logging.EventTransfer,
		logging.KeyDst, e.destination(tmp), logging.KeyError, err.Error())
}

// removeIfThere is Remove for a caller that only wants name gone, and is as
// well served by finding that it was already.
func removeIfThere(ctx context.Context, f fsys.FS, name string) error {
	if err := f.Remove(ctx, name); !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	return nil
}
