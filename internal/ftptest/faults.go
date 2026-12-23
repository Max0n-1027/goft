package ftptest

import (
	"errors"
	"fmt"
	"os"
	"sync/atomic"

	"github.com/spf13/afero"
)

// faultyFs is a file system that goes wrong as [Faults] says.
type faultyFs struct {
	afero.Fs
	faults *Faults
	cut    *atomic.Bool
}

// Remove answers both DELE and RMD.
func (f faultyFs) Remove(name string) error {
	if f.faults.RefuseRemove {
		return fmt.Errorf("remove %s: %w", name, os.ErrPermission)
	}
	return f.Fs.Remove(name)
}

// Open is what the server lists a directory through.
func (f faultyFs) Open(name string) (afero.File, error) {
	if name == f.faults.RefuseList {
		return nil, fmt.Errorf("open %s: %w", name, os.ErrPermission)
	}
	dir, err := f.Fs.Open(name)
	if err != nil {
		return nil, err
	}
	return renamedDir{File: dir, as: f.faults.ListAs}, nil
}

// OpenFile is what the server sends and receives files through.
func (f faultyFs) OpenFile(name string, flag int, perm os.FileMode) (afero.File, error) {
	file, err := f.Fs.OpenFile(name, flag, perm)
	if err != nil || flag != os.O_RDONLY || f.faults.CutDownload == 0 || f.cut.Swap(true) {
		return file, err
	}
	return &cutFile{File: file, left: f.faults.CutDownload}, nil
}

// renamedDir is a directory that lists some of its entries under other names.
type renamedDir struct {
	afero.File
	as map[string]string
}

func (d renamedDir) Readdir(n int) ([]os.FileInfo, error) {
	infos, err := d.File.Readdir(n)
	for i, fi := range infos {
		if as, ok := d.as[fi.Name()]; ok {
			infos[i] = renamedInfo{FileInfo: fi, name: as}
		}
	}
	return infos, err
}

type renamedInfo struct {
	os.FileInfo
	name string
}

func (i renamedInfo) Name() string { return i.name }

// cutFile fails to be read once left bytes of it have been.
type cutFile struct {
	afero.File
	left int64
}

func (f *cutFile) Read(p []byte) (int, error) {
	if f.left <= 0 {
		return 0, errors.New("the disk gave out")
	}
	n, err := f.File.Read(p[:min(int64(len(p)), f.left)])
	f.left -= int64(n)
	return n, err
}
