//go:build linux

package manager

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/hanwen/go-fuse/v2/fs"
	"github.com/hanwen/go-fuse/v2/fuse"
	"github.com/rs/zerolog"
	"github.com/sirrobot01/decypharr/internal/config"
	"github.com/sirrobot01/decypharr/pkg/storage"
)

type longNameRoot struct {
	fs.Inode
	fileName string
}

func (r *longNameRoot) OnAdd(ctx context.Context) {
	file := &fs.MemRegularFile{Data: []byte("media"), Attr: fuse.Attr{Mode: 0o444}}
	r.AddChild(r.fileName, r.NewPersistentInode(ctx, file, fs.StableAttr{}), true)
}

// The mount serves names longer than the 255 bytes other filesystems allow, so
// the folder and link made for such a release need shorter names.
func TestCreateSymlinksForNamesTooLongForTheFilesystem(t *testing.T) {
	config.SetConfigPath(t.TempDir())
	release := strings.Repeat("a", 300)
	fileName := release + ".mkv"

	mountPath := t.TempDir()
	server, err := fs.Mount(mountPath, &longNameRoot{fileName: fileName}, &fs.Options{})
	if err != nil {
		t.Skipf("FUSE is not available: %v", err)
	}
	t.Cleanup(func() { _ = server.Unmount() })

	entry := &storage.Entry{Name: release, SavePath: t.TempDir()}
	symlinkDir := entry.DownloadPath()
	if err := os.MkdirAll(symlinkDir, 0o755); err != nil {
		t.Fatalf("create download folder: %v", err)
	}

	d := &Downloader{logger: zerolog.Nop()}
	paths, err := d.createSymlinksWhenMountFilesAppear(t.Context(), entry, []*storage.File{{Name: fileName}}, mountPath, symlinkDir)
	if err != nil {
		t.Fatalf("create symlinks: %v", err)
	}
	if len(paths) != 1 {
		t.Fatalf("created %d symlinks, want 1", len(paths))
	}
	if target, err := os.Readlink(paths[0]); err != nil || target != filepath.Join(mountPath, fileName) {
		t.Fatalf("symlink target = %q, %v, want the full name on the mount", target, err)
	}
	if data, err := os.ReadFile(paths[0]); err != nil || string(data) != "media" {
		t.Fatalf("read through symlink = %q, %v", data, err)
	}
}
