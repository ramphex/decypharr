package vfs

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/rs/zerolog"
	fuseconfig "github.com/sirrobot01/decypharr/pkg/mount/dfs/config"
	"github.com/sirrobot01/decypharr/pkg/mount/dfs/vfs/ranges"
	"github.com/sirrobot01/decypharr/pkg/storage"
)

// Release names can be longer than the cache filesystem allows, on their own or
// once the metadata suffixes are added. Such a file must still open, keep its
// metadata, be protected while in use and be removable afterwards.
func TestCacheHandlesNamesTooLongForTheFilesystem(t *testing.T) {
	const fileSize = int64(64 << 10)

	for _, tc := range []struct {
		name                string
		entryName, filename string
	}{
		{"metadata name too long", strings.Repeat("e", 248), strings.Repeat("f", 248) + ".mkv"},
		{"only temporary name too long", "entry", strings.Repeat("f", 243) + ".mkv"},
		{"file name too long", strings.Repeat("e", 254), strings.Repeat("f", 254) + ".mkv"},
		{"folder name too long", strings.Repeat("e", 300), "file.mkv"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			cacheDir := t.TempDir()
			var logs bytes.Buffer
			open := func() (*Cache, *CacheItem) {
				t.Helper()
				c, err := NewCache(t.Context(), &persistedNZBBackend{entry: &storage.Entry{}}, &fuseconfig.FuseConfig{
					CacheDir:             cacheDir,
					CacheDiskSize:        1 << 30,
					CacheExpiry:          time.Hour,
					CacheCleanupInterval: time.Hour,
				})
				if err != nil {
					t.Fatal(err)
				}
				t.Cleanup(func() { _ = c.Close() })
				c.logger = zerolog.New(&logs)
				item, err := c.GetItem(tc.entryName, tc.filename, fileSize)
				if err != nil {
					t.Fatalf("open cache item: %v", err)
				}
				return c, item
			}

			c, item := open()
			if _, err := item.buf.WriteAt(make([]byte, fileSize), 0); err != nil {
				t.Fatal(err)
			}
			if again, err := c.GetItem(tc.entryName, tc.filename, fileSize); err != nil || again != item {
				t.Fatalf("second open returned %p, %v, want the same item %p", again, err, item)
			}
			// The metadata writer runs in the background.
			scan := c.scanDiskCandidates()
			for deadline := time.Now().Add(10 * time.Second); len(scan.candidates) == 0 && time.Now().Before(deadline); {
				time.Sleep(20 * time.Millisecond)
				scan = c.scanDiskCandidates()
			}
			if len(scan.candidates) != 1 || !scan.candidates[0].inMap {
				t.Fatalf("scan did not recognise the open item: %+v", scan.candidates)
			}
			if err := c.Close(); err != nil {
				t.Fatal(err)
			}

			// A restart has to find the cached bytes again.
			c, item = open()
			if !item.HasRange(ranges.Range{Pos: 0, Size: fileSize}) {
				t.Fatal("cached bytes were lost on reopen")
			}
			c.PurgeCache()
			files, err := filepath.Glob(filepath.Join(cacheDir, "*", "*"))
			if err != nil {
				t.Fatal(err)
			}
			if len(files) != 0 {
				t.Fatalf("purge left %d files behind", len(files))
			}
			if strings.Contains(logs.String(), `"level":"warn"`) {
				t.Fatalf("unexpected warnings: %s", logs.String())
			}
		})
	}
}

// Names that fit must keep their place on disk, so an upgrade keeps the cache.
func TestCacheDiskNamesKeepNamesThatFit(t *testing.T) {
	entryName, filename := strings.Repeat("e", 255), strings.Repeat("f", 242)+".mkv"
	dirName, dataName := cacheDiskNames(entryName, filename)
	if dirName != entryName || dataName != filename {
		t.Fatalf("names changed: %q, %q", dirName, dataName)
	}
	if err := os.WriteFile(filepath.Join(t.TempDir(), dataName+metaSuffix+metaTmpSuffix), nil, 0o644); err != nil {
		t.Fatal(err)
	}
}
