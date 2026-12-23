package logging

import (
	"errors"
	"io"
	"os"
	"path/filepath"
	"sync"
	"time"

	"github.com/Max0n-1027/goft/internal/config"
	"github.com/Max0n-1027/goft/internal/i18n"
	"github.com/Max0n-1027/goft/internal/lock"
)

// Outputs opens the places logs are written to — files, stdout, stderr — each
// once, however many loggers write there, and closes them together.
//
// One process runs several jobs, and two of them may name the same log file. A
// file is rotated by whoever writes it, and two writers rotating one file each
// believe they own it and pull it from under the other, so a file is opened
// once and shared. Each write is one whole record, made under the writer's own
// lock, so records from different jobs never interleave inside a line.
//
// The same goes for two processes, which cannot share a writer. A file is
// therefore locked for as long as it is open, and a file another process is
// writing is refused.
type Outputs struct {
	mu    sync.Mutex
	now   func() time.Time
	locks string
	files map[string]logFile // by config.PathKey

	stdout, stderr io.Writer
}

// logFile is an open log file and the lock that keeps other processes off it.
type logFile struct {
	io.WriteCloser
	lock *lock.Lock
}

// Close closes the file, then lets other processes have it.
func (f logFile) Close() error {
	return errors.Join(f.WriteCloser.Close(), f.lock.Release())
}

// NewOutputs returns an empty set of outputs. locks is the directory the locks
// of the log files are kept in. now is used for date based rotation; nil means
// time.Now.
func NewOutputs(locks string, now func() time.Time) *Outputs {
	if now == nil {
		now = time.Now
	}
	return &Outputs{
		now:    now,
		locks:  locks,
		files:  map[string]logFile{},
		stdout: &lockedWriter{w: os.Stdout},
		stderr: &lockedWriter{w: os.Stderr},
	}
}

// For returns the writer for a log section: its file, opened once and shared,
// or stdout — stderr when the human readable console has stdout.
//
// Every logger writing to one file shares its rotation, so the settings of the
// first to ask decide it; [config.Validate] has already refused a
// configuration where they would differ. A file another process is writing is
// an error wrapping [lock.ErrLogHeld]; one that cannot be opened for writing is
// an error too.
func (o *Outputs) For(l config.Log, console bool) (io.Writer, error) {
	switch {
	case l.Path != "":
		return o.file(l)
	case console:
		return o.stderr, nil
	default:
		return o.stdout, nil
	}
}

// Stdout is the shared, locked stdout, for the human readable output to write
// through so that its lines and those of a log on stdout never mix mid-line.
func (o *Outputs) Stdout() io.Writer { return o.stdout }

func (o *Outputs) file(l config.Log) (io.Writer, error) {
	path, err := filepath.Abs(l.Path)
	if err != nil {
		return nil, err
	}
	// Keyed so that two spellings of one file, Logs\jobs.log and
	// logs\jobs.log on Windows, share one writer rather than rotating the file
	// under each other.
	key := config.PathKey(path)
	o.mu.Lock()
	defer o.mu.Unlock()
	if w, ok := o.files[key]; ok {
		return w, nil
	}
	held, err := lock.AcquireLog(o.locks, path, key)
	if err != nil {
		return nil, err
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		_ = held.Release()
		return nil, err
	}
	l.Path = path
	f := logFile{WriteCloser: newRotatingWriter(l, o.now), lock: held}
	// The writer opens its file on the first write, and slog drops the error
	// of a record that cannot be written. Writing nothing has it opened here,
	// where a log that cannot be kept stops the job before it does anything.
	if _, err := f.Write(nil); err != nil {
		_ = f.Close()
		return nil, i18n.Errorf("log file %s cannot be written: %w", path, err)
	}
	o.files[key] = f
	return f, nil
}

// Close closes every file that was opened, and releases its lock.
func (o *Outputs) Close() error {
	o.mu.Lock()
	defer o.mu.Unlock()
	var errs []error
	for path, w := range o.files {
		errs = append(errs, w.Close())
		delete(o.files, path)
	}
	return errors.Join(errs...)
}

// lockedWriter makes each write to a shared stream whole, so that records and
// lines written from different goroutines never interleave.
type lockedWriter struct {
	mu sync.Mutex
	w  io.Writer
}

func (l *lockedWriter) Write(p []byte) (int, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.w.Write(p)
}
