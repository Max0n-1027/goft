package logging

import (
	"bufio"
	"bytes"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/Max0n-1027/goft/internal/config"
	"github.com/Max0n-1027/goft/internal/lock"
)

// sized is a log section with the defaults a configuration gets: one file,
// rotated by size.
func sized(path string) config.Log {
	return config.Log{Path: path, Rotation: config.RotationSize, MaxSizeMB: 100}
}

func TestJobsNamingOneFileShareItWithoutMixingTheirRecords(t *testing.T) {
	dir := t.TempDir()
	t.Chdir(dir)
	o := NewOutputs(t.TempDir(), nil)

	// The same file, named once relatively and once in full.
	a, err := New(Options{Log: sized("jobs.log"), Job: "a", Direction: config.DirSend, Outputs: o})
	if err != nil {
		t.Fatal(err)
	}
	b, err := New(Options{Log: sized(filepath.Join(dir, "jobs.log")), Job: "b", Direction: config.DirRecv, Outputs: o})
	if err != nil {
		t.Fatal(err)
	}
	if len(o.files) != 1 {
		t.Fatalf("%d files opened for one path, want 1", len(o.files))
	}

	const each = 200
	var wg sync.WaitGroup
	for _, l := range []func(string, ...any){a.Info, b.Info} {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for i := range each {
				l("record", "i", i, "padding", strings.Repeat("x", 512))
			}
		}()
	}
	wg.Wait()
	if err := o.Close(); err != nil {
		t.Fatal(err)
	}

	f, err := os.Open(filepath.Join(dir, "jobs.log"))
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	count := map[string]int{}
	sc := bufio.NewScanner(f)
	sc.Buffer(nil, 1<<20)
	for sc.Scan() {
		var r map[string]any
		if err := json.Unmarshal(sc.Bytes(), &r); err != nil {
			t.Fatalf("records ran into each other: %q", sc.Text())
		}
		count[r[KeyJob].(string)+" "+r[KeyDirection].(string)]++
	}
	if count["a send"] != each || count["b recv"] != each {
		t.Errorf("records by job = %v, want %d of each", count, each)
	}
}

func TestALogFileGetsTheDirectoryItNeeds(t *testing.T) {
	path := filepath.Join(t.TempDir(), "var", "log", "goft", "job.log")
	o := NewOutputs(t.TempDir(), nil)
	l, err := New(Options{Log: sized(path), Job: "j", Outputs: o})
	if err != nil {
		t.Fatal(err)
	}
	l.Info("hello")
	if err := o.Close(); err != nil {
		t.Fatal(err)
	}
	if b, err := os.ReadFile(path); err != nil || !strings.Contains(string(b), `"msg":"hello"`) {
		t.Errorf("read %s: %q, %v", path, b, err)
	}
}

func TestALogFileThatCannotBeCreatedIsAnError(t *testing.T) {
	blocker := filepath.Join(t.TempDir(), "file")
	if err := os.WriteFile(blocker, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	// A directory cannot be made inside a file.
	_, err := New(Options{Log: sized(filepath.Join(blocker, "job.log")), Outputs: NewOutputs(t.TempDir(), nil)})
	if err == nil {
		t.Error("New() accepted a log under a file")
	}
}

func TestALogFileThatCannotBeWrittenIsAnError(t *testing.T) {
	// slog has nobody to tell of a record that could not be written, so a job
	// would send, and delete, without leaving a trace. It is found out before
	// anything is done.
	locks := t.TempDir()
	for _, rotation := range []config.Rotation{config.RotationSize, config.RotationDaily} {
		// The directory is there and can be written to, but no file system
		// takes a name this long, whoever asks.
		l := sized(filepath.Join(t.TempDir(), strings.Repeat("x", 300)+".log"))
		l.Rotation = rotation
		// Asked twice, since the first refusal must not leave the file locked.
		for range 2 {
			_, err := New(Options{Log: l, Outputs: NewOutputs(locks, nil)})
			if err == nil || !strings.Contains(err.Error(), "cannot be written") {
				t.Errorf("%s: New() = %v, want the log refused", rotation, err)
			}
		}
	}
}

func TestWithoutAFileTheLogGivesStdoutToTheConsole(t *testing.T) {
	var stdout, stderr bytes.Buffer
	o := NewOutputs(t.TempDir(), nil)
	o.stdout, o.stderr = &lockedWriter{w: &stdout}, &lockedWriter{w: &stderr}

	plain, err := New(Options{Outputs: o})
	if err != nil {
		t.Fatal(err)
	}
	plain.Info("to stdout")
	withConsole, err := New(Options{ConsoleEnabled: true, Outputs: o})
	if err != nil {
		t.Fatal(err)
	}
	withConsole.Info("to stderr")
	if _, err := o.Stdout().Write([]byte("console line\n")); err != nil {
		t.Fatal(err)
	}

	if !strings.Contains(stdout.String(), "to stdout") || strings.Contains(stdout.String(), "to stderr") {
		t.Errorf("stdout = %q", stdout.String())
	}
	if !strings.Contains(stderr.String(), "to stderr") {
		t.Errorf("stderr = %q, want the log moved off the console's stdout", stderr.String())
	}
	if !strings.HasSuffix(stdout.String(), "console line\n") {
		t.Errorf("the console does not write through the shared stdout: %q", stdout.String())
	}
}

func TestTheServiceLogNamesNoJob(t *testing.T) {
	var buf bytes.Buffer
	o := NewOutputs(t.TempDir(), nil)
	o.stdout = &lockedWriter{w: &buf}
	l, err := New(Options{Outputs: o})
	if err != nil {
		t.Fatal(err)
	}
	l.Info("service starting", KeyEvent, EventService)
	var r map[string]any
	if err := json.Unmarshal(buf.Bytes(), &r); err != nil {
		t.Fatal(err)
	}
	if _, ok := r[KeyJob]; ok {
		t.Errorf("the service's record names a job: %v", r)
	}
	if _, ok := r[KeyDirection]; ok {
		t.Errorf("the service's record names a direction: %v", r)
	}
}

func TestTwoSpellingsOfOneFileShareItsWriter(t *testing.T) {
	if runtime.GOOS != "windows" && runtime.GOOS != "darwin" {
		t.Skip("file names keep their case here, so the two spellings are two files")
	}
	dir := t.TempDir()
	o := NewOutputs(t.TempDir(), nil)
	defer o.Close()
	for _, name := range []string{"jobs.log", "JOBS.log"} {
		if _, err := New(Options{Log: sized(filepath.Join(dir, name)), Outputs: o}); err != nil {
			t.Fatal(err)
		}
	}
	if len(o.files) != 1 {
		t.Errorf("%d writers for one file, want 1", len(o.files))
	}
}

func TestAFileAnotherProcessIsWritingIsRefused(t *testing.T) {
	for _, rotation := range []config.Rotation{config.RotationSize, config.RotationDaily} {
		t.Run(string(rotation), func(t *testing.T) {
			dir, locks := t.TempDir(), t.TempDir()
			l := sized(filepath.Join(dir, "jobs.log"))
			l.Rotation = rotation

			// Two sets of outputs are what two processes have.
			first, second := NewOutputs(locks, nil), NewOutputs(locks, nil)
			log, err := New(Options{Log: l, Outputs: first})
			if err != nil {
				t.Fatal(err)
			}
			log.Info("one")
			if _, err := New(Options{Log: l, Outputs: second}); !errors.Is(err, lock.ErrLogHeld) {
				t.Fatalf("New for a log in use = %v, want ErrLogHeld", err)
			}

			// Its own process may open it as often as it has jobs.
			again, err := New(Options{Log: l, Outputs: first})
			if err != nil {
				t.Fatalf("New for the process that has it = %v", err)
			}
			again.Info("two")

			// Once the first has finished, the other carries on after it.
			if err := first.Close(); err != nil {
				t.Fatal(err)
			}
			log, err = New(Options{Log: l, Outputs: second})
			if err != nil {
				t.Fatalf("New after the first closed it = %v", err)
			}
			log.Info("three")
			if err := second.Close(); err != nil {
				t.Fatal(err)
			}

			files, err := filepath.Glob(filepath.Join(dir, "*"))
			if err != nil || len(files) != 1 {
				t.Fatalf("files = %v, %v, want the one log", files, err)
			}
			raw, err := os.ReadFile(files[0])
			if err != nil {
				t.Fatal(err)
			}
			var got []string
			for line := range strings.Lines(string(raw)) {
				var r struct{ Msg string }
				if err := json.Unmarshal([]byte(line), &r); err != nil {
					t.Fatalf("broken record %q: %v", line, err)
				}
				got = append(got, r.Msg)
			}
			if want := []string{"one", "two", "three"}; !slices.Equal(got, want) {
				t.Errorf("records = %v, want %v", got, want)
			}
		})
	}
}

func TestALogWithoutAFileNeedsNoLock(t *testing.T) {
	locks := filepath.Join(t.TempDir(), "locks")
	for _, console := range []bool{false, true} {
		if _, err := New(Options{ConsoleEnabled: console, Outputs: NewOutputs(locks, nil)}); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := os.Stat(locks); !os.IsNotExist(err) {
		t.Errorf("the lock directory was created for a log on a stream: %v", err)
	}
}

func TestALogThatCannotBeOpenedIsNotLeftLocked(t *testing.T) {
	dir, locks := t.TempDir(), t.TempDir()
	blocker := filepath.Join(dir, "logs")
	if err := os.WriteFile(blocker, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	l := sized(filepath.Join(blocker, "job.log"))
	o := NewOutputs(locks, nil)
	if _, err := New(Options{Log: l, Outputs: o}); err == nil {
		t.Fatal("a log under a file was opened")
	}
	if err := os.Remove(blocker); err != nil {
		t.Fatal(err)
	}
	other := NewOutputs(locks, nil)
	if _, err := New(Options{Log: l, Outputs: other}); err != nil {
		t.Errorf("New once the way is clear = %v", err)
	}
	if err := other.Close(); err != nil {
		t.Fatal(err)
	}
}
