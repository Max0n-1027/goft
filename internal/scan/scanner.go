package scan

import (
	"context"
	"time"

	"github.com/Max0n-1027/goft/internal/fsys"
)

// File is one transfer candidate, addressed relative to the sending root.
type File struct {
	// Path is slash separated and relative to the root, on every platform.
	Path string
	// Size and ModTime are what the settling check compares between cycles.
	Size    int64
	ModTime time.Time
}

// Tree is everything one walk found: the files the filter selects, and the
// directories below the root it went into, so including those it found
// nothing in.
type Tree struct {
	Files []File
	// Dirs are slash separated and relative to the root, each listed before
	// the directories inside it. The root itself is not among them.
	Dirs []string
	// Others marks the directories, the root as "", that hold something the
	// walk left out: a file the filter does not select, a directory it prunes
	// or that a walk without recursion does not go into, or anything that is
	// neither a regular file nor a directory. Such a directory is never empty
	// for having its files taken away.
	Others map[string]bool
}

// Scan lists candidates below src. With recursive false only the root is read;
// otherwise directories are descended unless the filter prunes them.
func Scan(ctx context.Context, src fsys.FS, recursive bool, f *Filter) ([]File, error) {
	tree, err := Walk(ctx, src, recursive, f)
	return tree.Files, err
}

// Walk is [Scan] that also reports the directories it went into, which is
// what delete_extraneous needs to tell a directory the source has from one it
// does not.
func Walk(ctx context.Context, src fsys.FS, recursive bool, f *Filter) (Tree, error) {
	out := Tree{Others: map[string]bool{}}
	if err := walk(ctx, src, "", recursive, f, &out); err != nil {
		return Tree{}, err
	}
	return out, nil
}

func walk(ctx context.Context, src fsys.FS, dir string, recursive bool, f *Filter, out *Tree) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	entries, err := src.List(ctx, dir)
	if err != nil {
		return err
	}
	for _, e := range entries {
		switch {
		case e.IsDir && recursive && f.MatchDir(e.Name):
			sub := fsys.Join(dir, e.Name)
			out.Dirs = append(out.Dirs, sub)
			if err := walk(ctx, src, sub, recursive, f, out); err != nil {
				return err
			}
		case e.IsRegular && f.MatchFile(e.Name):
			out.Files = append(out.Files, File{
				Path:    fsys.Join(dir, e.Name),
				Size:    e.Size,
				ModTime: e.ModTime,
			})
		default:
			out.Others[dir] = true
		}
	}
	return nil
}
