package scan

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/Max0n-1027/goft/internal/fsys"
	"github.com/Max0n-1027/goft/internal/i18n"
)

func write(t *testing.T, dir, name, body string) {
	t.Helper()
	p := filepath.Join(dir, filepath.FromSlash(name))
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
}

func paths(files []File) []string {
	out := make([]string, len(files))
	for i, f := range files {
		out[i] = f.Path
	}
	return out
}

func TestScanAppliesIncludeThenExclude(t *testing.T) {
	dir := t.TempDir()
	write(t, dir, "a.csv", "a")
	write(t, dir, "b.csv", "b")
	write(t, dir, "b.csv.part", "partial")
	write(t, dir, "notes.txt", "x")

	got, err := Scan(context.Background(), fsys.NewLocal(dir), false,
		NewFilter([]string{"*.csv"}, []string{"b.*"}))
	if err != nil {
		t.Fatal(err)
	}
	if want := []string{"a.csv"}; !equal(paths(got), want) {
		t.Errorf("Scan() = %v, want %v", paths(got), want)
	}
}

func TestScanIgnoresSubdirectoriesUnlessRecursive(t *testing.T) {
	dir := t.TempDir()
	write(t, dir, "top.csv", "1")
	write(t, dir, "sub/deep.csv", "2")

	flat, err := Scan(context.Background(), fsys.NewLocal(dir), false, NewFilter(nil, nil))
	if err != nil {
		t.Fatal(err)
	}
	if want := []string{"top.csv"}; !equal(paths(flat), want) {
		t.Errorf("non-recursive Scan() = %v, want %v", paths(flat), want)
	}

	deep, err := Scan(context.Background(), fsys.NewLocal(dir), true, NewFilter(nil, nil))
	if err != nil {
		t.Fatal(err)
	}
	if want := []string{"top.csv", "sub/deep.csv"}; !sameSet(paths(deep), want) {
		t.Errorf("recursive Scan() = %v, want %v", paths(deep), want)
	}
}

func TestScanPrunesExcludedDirectories(t *testing.T) {
	dir := t.TempDir()
	write(t, dir, "keep/a.csv", "1")
	write(t, dir, ".git/objects/b.csv", "2")

	got, err := Scan(context.Background(), fsys.NewLocal(dir), true, NewFilter(nil, []string{".*"}))
	if err != nil {
		t.Fatal(err)
	}
	if want := []string{"keep/a.csv"}; !equal(paths(got), want) {
		t.Errorf("Scan() = %v, want %v: an excluded directory should be pruned whole", paths(got), want)
	}
}

func TestScanNeverPicksUpItsOwnTempFiles(t *testing.T) {
	dir := t.TempDir()
	write(t, dir, "a.csv", "a")
	write(t, dir, "b.csv"+fsys.TempSuffix, "in flight")

	// A user who overrides exclude must not thereby start transferring goft's
	// own in-flight files, so the suffix is excluded unconditionally.
	got, err := Scan(context.Background(), fsys.NewLocal(dir), false,
		NewFilter([]string{"*"}, []string{"nothing-matches"}))
	if err != nil {
		t.Fatal(err)
	}
	if want := []string{"a.csv"}; !equal(paths(got), want) {
		t.Errorf("Scan() = %v, want %v", paths(got), want)
	}
}

func TestScanSkipsIrregularEntries(t *testing.T) {
	dir := t.TempDir()
	write(t, dir, "real.csv", "1")
	if err := os.Symlink(filepath.Join(dir, "real.csv"), filepath.Join(dir, "link.csv")); err != nil {
		t.Skipf("symlinks unavailable: %v", err)
	}

	got, err := Scan(context.Background(), fsys.NewLocal(dir), false, NewFilter(nil, nil))
	if err != nil {
		t.Fatal(err)
	}
	if want := []string{"real.csv"}; !equal(paths(got), want) {
		t.Errorf("Scan() = %v, want %v: only regular files are transferred", paths(got), want)
	}
}

func TestStabilizerWaitsForFilesToSettle(t *testing.T) {
	now := time.Date(2026, 8, 21, 10, 0, 0, 0, time.UTC)
	s := NewStabilizer(3*time.Second, func() time.Time { return now })

	growing := []File{{Path: "a", Size: 10, ModTime: now}}
	if got := s.Observe(growing); len(got) != 0 {
		t.Fatalf("a file seen for the first time cannot be settled yet, got %v", paths(got))
	}

	// Still growing two seconds later.
	now = now.Add(2 * time.Second)
	growing = []File{{Path: "a", Size: 20, ModTime: now}}
	if got := s.Observe(growing); len(got) != 0 {
		t.Fatalf("a file that changed must restart the wait, got %v", paths(got))
	}

	// Unchanged, but not for long enough yet.
	now = now.Add(2 * time.Second)
	steady := []File{{Path: "a", Size: 20, ModTime: now.Add(-2 * time.Second)}}
	if got := s.Observe(steady); len(got) != 0 {
		t.Fatalf("only 2s of the 3s wait has passed, got %v", paths(got))
	}

	now = now.Add(2 * time.Second)
	if got := s.Observe(steady); len(got) != 1 {
		t.Fatalf("the file has been unchanged for 4s and should be settled, got %v", paths(got))
	}
}

func TestStabilizerAccumulatesAcrossShortPolls(t *testing.T) {
	// A poll interval shorter than the settle duration must not shorten the
	// wait: the timestamp of the last change is what counts, not the gap
	// between two observations.
	now := time.Date(2026, 8, 21, 10, 0, 0, 0, time.UTC)
	s := NewStabilizer(10*time.Second, func() time.Time { return now })

	f := []File{{Path: "a", Size: 1, ModTime: now}}
	s.Observe(f)
	for i := 0; i < 4; i++ {
		now = now.Add(time.Second)
		if got := s.Observe(f); len(got) != 0 {
			t.Fatalf("settled after only %ds of a 10s wait", i+1)
		}
	}
	now = now.Add(6 * time.Second)
	if got := s.Observe(f); len(got) != 1 {
		t.Fatal("want the file settled once 10s have passed")
	}
}

func TestStabilizerForgetsVanishedFiles(t *testing.T) {
	now := time.Date(2026, 8, 21, 10, 0, 0, 0, time.UTC)
	s := NewStabilizer(time.Minute, func() time.Time { return now })

	f := []File{{Path: "gone", Size: 1, ModTime: now}}
	s.Observe(f)
	now = now.Add(2 * time.Minute)
	s.Observe(nil)

	// The file is back, but it is not the one that was being watched: whatever
	// wrote it started again, so the settle time starts again with it.
	if stable := s.Observe(f); len(stable) != 0 {
		t.Error("a path that left the listing and returned should settle from scratch")
	}
}

func equal(got, want []string) bool {
	if len(got) != len(want) {
		return false
	}
	for i := range got {
		if got[i] != want[i] {
			return false
		}
	}
	return true
}

func sameSet(got, want []string) bool {
	if len(got) != len(want) {
		return false
	}
	seen := map[string]bool{}
	for _, g := range got {
		seen[g] = true
	}
	for _, w := range want {
		if !seen[w] {
			return false
		}
	}
	return true
}

func TestWalkReportsTheDirectoriesAndWhatItLeftOut(t *testing.T) {
	dir := t.TempDir()
	write(t, dir, "a.csv", "1")
	write(t, dir, "full/b.csv", "2")
	write(t, dir, "full/deeper/c.csv", "3")
	write(t, dir, "mixed/d.csv", "4")
	write(t, dir, "mixed/.hidden", "excluded")
	write(t, dir, ".pruned/e.csv", "under an excluded directory")
	if err := os.Mkdir(filepath.Join(dir, "empty"), 0o755); err != nil {
		t.Fatal(err)
	}

	tree, err := Walk(context.Background(), fsys.NewLocal(dir), true, NewFilter(nil, []string{".*"}))
	if err != nil {
		t.Fatal(err)
	}
	if want := []string{"a.csv", "full/b.csv", "full/deeper/c.csv", "mixed/d.csv"}; !equal(paths(tree.Files), want) {
		t.Errorf("Files = %v, want %v", paths(tree.Files), want)
	}
	if want := []string{"empty", "full", "full/deeper", "mixed"}; !equal(tree.Dirs, want) {
		t.Errorf("Dirs = %v, want %v", tree.Dirs, want)
	}
	// The root holds .pruned, and mixed holds .hidden: neither is empty
	// without what the walk left out.
	if len(tree.Others) != 2 || !tree.Others[""] || !tree.Others["mixed"] {
		t.Errorf("Others = %v, want the root and mixed", tree.Others)
	}

	flat, err := Walk(context.Background(), fsys.NewLocal(dir), false, NewFilter(nil, []string{".*"}))
	if err != nil {
		t.Fatal(err)
	}
	if len(flat.Dirs) != 0 || !flat.Others[""] {
		t.Errorf("without recursion: Dirs %v, Others %v: want no directories entered, and the root holding what was not", flat.Dirs, flat.Others)
	}
}

// refusing is a source whose listing of one directory is refused.
type refusing struct {
	fsys.FS
	dir string
}

func (r refusing) List(ctx context.Context, dir string) ([]fsys.Entry, error) {
	if dir == r.dir {
		return nil, os.ErrPermission
	}
	return r.FS.List(ctx, dir)
}

func TestWalkStopsAtAListingItCannotRead(t *testing.T) {
	dir := t.TempDir()
	write(t, dir, "sub/a.csv", "1")
	// The error names a directory below the root, and says so in Japanese too.
	for refused, want := range map[string][2]string{
		"":    {"permission denied", "permission denied"},
		"sub": {"list sub: permission denied", "sub の一覧: permission denied"},
	} {
		src := refusing{FS: fsys.NewLocal(dir), dir: refused}
		tree, err := Walk(context.Background(), src, true, NewFilter(nil, nil))
		if !errors.Is(err, os.ErrPermission) || tree.Files != nil {
			t.Errorf("listing %q refused: Walk = %+v, %v, want the error and nothing else", refused, tree, err)
		}
		var unlisted *DirError
		if !errors.As(err, &unlisted) || unlisted.Dir != refused {
			t.Errorf("listing %q refused: the error is %#v, want it to say which directory", refused, err)
		}
		if en, ja := err.Error(), i18n.Japanese.Error(err); en != want[0] || ja != want[1] {
			t.Errorf("listing %q refused: %q and %q, want %q", refused, en, ja, want)
		}
	}
}
