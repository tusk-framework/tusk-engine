//go:build aix || darwin || dragonfly || freebsd || netbsd || openbsd || solaris

package runtime

import (
	"fmt"
	"os"
	"path/filepath"

	"golang.org/x/sys/unix"
)

type otherUnixWorkerDirectory struct {
	root        *os.File
	tusk        *os.File
	runtime     *os.File
	rootPath    string
	tuskPath    string
	runtimePath string
}

func keepWorkerIdentity(file *os.File) *os.File {
	return file
}

func openWorkerDirectory(root string) (workerDirectory, error) {
	rootFD, err := unix.Open(root, unix.O_RDONLY|unix.O_DIRECTORY|unix.O_NOFOLLOW|unix.O_CLOEXEC, 0)
	if err != nil {
		return nil, fmt.Errorf("open project root: %w", err)
	}
	d := &otherUnixWorkerDirectory{root: os.NewFile(uintptr(rootFD), root), rootPath: root}
	d.tuskPath = filepath.Join(root, ".tusk")
	d.runtimePath = filepath.Join(d.tuskPath, "runtime")
	if d.tusk, err = openOtherUnixChild(d.root, ".tusk", d.tuskPath); err != nil {
		_ = d.Close()
		return nil, err
	}
	if d.runtime, err = openOtherUnixChild(d.tusk, "runtime", d.runtimePath); err != nil {
		_ = d.Close()
		return nil, err
	}
	if !d.StillAtPath() {
		_ = d.Close()
		return nil, fmt.Errorf("runtime directory changed while opening")
	}
	return d, nil
}

func openOtherUnixChild(parent *os.File, name, path string) (*os.File, error) {
	if err := unix.Mkdirat(int(parent.Fd()), name, 0o700); err != nil && err != unix.EEXIST {
		return nil, fmt.Errorf("create runtime directory %q: %w", path, err)
	}
	fd, err := unix.Openat(int(parent.Fd()), name, unix.O_RDONLY|unix.O_DIRECTORY|unix.O_NOFOLLOW|unix.O_CLOEXEC, 0)
	if err != nil {
		return nil, fmt.Errorf("open runtime directory %q: %w", path, err)
	}
	return os.NewFile(uintptr(fd), path), nil
}

func (d *otherUnixWorkerDirectory) StillAtPath() bool {
	for _, pair := range []struct {
		path string
		file *os.File
	}{{d.rootPath, d.root}, {d.tuskPath, d.tusk}, {d.runtimePath, d.runtime}} {
		if pair.file == nil {
			return false
		}
		pathInfo, pathErr := os.Lstat(pair.path)
		handleInfo, handleErr := pair.file.Stat()
		if pathErr != nil || handleErr != nil || !pathInfo.IsDir() || !os.SameFile(pathInfo, handleInfo) {
			return false
		}
	}
	return true
}

func (d *otherUnixWorkerDirectory) CreateTemp() (*os.File, string, error) {
	name, err := randomWorkerName(".worker-tmp-")
	if err != nil {
		return nil, "", err
	}
	fd, err := unix.Openat(int(d.runtime.Fd()), name, unix.O_CREAT|unix.O_EXCL|unix.O_RDWR|unix.O_NOFOLLOW|unix.O_CLOEXEC, 0o600)
	if err != nil {
		return nil, "", fmt.Errorf("create temporary worker %q: %w", name, err)
	}
	return os.NewFile(uintptr(fd), filepath.Join(d.runtimePath, name)), name, nil
}

func (d *otherUnixWorkerDirectory) Publish(_ *os.File, tempName string) error {
	if tempName == "" {
		return fmt.Errorf("missing temporary worker filename")
	}
	return unix.Linkat(int(d.runtime.Fd()), tempName, int(d.runtime.Fd()), "worker.php", 0)
}

func (d *otherUnixWorkerDirectory) MoveToQuarantine() (string, error) {
	name, err := randomWorkerName(".worker-quarantine-")
	if err != nil {
		return "", err
	}
	if err := unix.Renameat(int(d.runtime.Fd()), "worker.php", int(d.runtime.Fd()), name); err != nil {
		return "", err
	}
	return name, nil
}

func (d *otherUnixWorkerDirectory) Restore(name string) error {
	return fmt.Errorf("cannot restore %q after quarantine ownership changed on Unix", name)
}

func (d *otherUnixWorkerDirectory) RemoveOwned(name string, _ os.FileInfo) error {
	return fmt.Errorf("cannot conditionally unlink %q by file identity on Unix", name)
}

func (d *otherUnixWorkerDirectory) Stat(name string) (os.FileInfo, error) {
	fd, err := unix.Openat(int(d.runtime.Fd()), name, unix.O_RDONLY|unix.O_NONBLOCK|unix.O_NOFOLLOW|unix.O_CLOEXEC, 0)
	if err != nil {
		return nil, err
	}
	file := os.NewFile(uintptr(fd), name)
	defer file.Close()
	return file.Stat()
}

func (d *otherUnixWorkerDirectory) Close() error {
	for _, file := range []*os.File{d.runtime, d.tusk, d.root} {
		if file != nil {
			_ = file.Close()
		}
	}
	return nil
}
