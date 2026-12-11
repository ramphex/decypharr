package reacquire

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"sync"
	"testing"
	"testing/synctest"
	"time"

	"github.com/sirrobot01/decypharr/pkg/arr"
)

// fakeReimportSonarr serves a series whose bound episode file was replaced by
// a re-import: file 100 is gone and file 200 now holds the episode.
func fakeReimportSonarr(t *testing.T, libraryPath string) (*arr.Service, arr.Arr, func() []string) {
	t.Helper()
	configureArrHTTPTest(t)
	var mu sync.Mutex
	var deleted []string
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, request *http.Request) {
		switch {
		case request.Method == http.MethodGet && request.URL.Path == "/api/v3/episodefile/100":
			http.NotFound(w, request)
		case request.Method == http.MethodGet && request.URL.Path == "/api/v3/episodefile":
			_, _ = fmt.Fprintf(w, `[{"id":200,"seriesId":7,"seasonNumber":1,"path":%q},{"id":201,"seriesId":7,"seasonNumber":1,"path":"/library/other.mkv"}]`, libraryPath)
		case request.Method == http.MethodGet && request.URL.Path == "/api/v3/episode":
			_, _ = fmt.Fprint(w, `[{"id":1001,"episodeFileId":200},{"id":1002,"episodeFileId":201}]`)
		case request.Method == http.MethodDelete:
			mu.Lock()
			deleted = append(deleted, request.URL.Path)
			mu.Unlock()
			w.WriteHeader(http.StatusOK)
		default:
			http.NotFound(w, request)
		}
	}))
	t.Cleanup(server.Close)
	arrs := arr.New()
	instance := arr.Arr{Name: "sonarr", Host: server.URL, Token: "secret", Type: arr.Sonarr}
	arrs.AddOrUpdate(instance)
	return arrs, instance, func() []string {
		mu.Lock()
		defer mu.Unlock()
		return slices.Clone(deleted)
	}
}

func reimportBinding(libraryPath string) Binding {
	return Binding{
		ArrName: "sonarr", ArrType: arr.Sonarr,
		EntryID: "pack-entry", EntryFileID: "file-02", EntryFileName: "e02.mkv",
		ArrFileID: 100, LibraryPath: libraryPath,
		SeriesID: 7, SeasonNumber: 1, EpisodeIDs: []int{1001},
		Confidence: ConfidenceExactPath,
	}
}

func linkLibraryFile(t *testing.T, target string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "e02.mkv")
	if err := os.Symlink(target, path); err != nil {
		t.Fatal(err)
	}
	return path
}

func TestDeleteArrFilesFindsReimportedFile(t *testing.T) {
	path := linkLibraryFile(t, "/mnt/managed/Example.Show.S01/e02.mkv")
	arrs, instance, deleted := fakeReimportSonarr(t, path)
	handler := &arrHandler{arrs: arrs}

	if err := handler.deleteArrFiles(t.Context(), instance, []Binding{reimportBinding(path)}); err != nil {
		t.Fatal(err)
	}
	if got := deleted(); !slices.Equal(got, []string{"/api/v3/episodefile/200"}) {
		t.Fatalf("deleted %v, want the re-imported file 200 only", got)
	}
}

func TestDeleteArrFilesKeepsReplacementAtSamePath(t *testing.T) {
	// Another release was imported to the same library path: not ours to delete.
	path := linkLibraryFile(t, "/mnt/managed/Other.Release/other-e02.mkv")
	arrs, instance, deleted := fakeReimportSonarr(t, path)
	handler := &arrHandler{arrs: arrs}

	if err := handler.deleteArrFiles(t.Context(), instance, []Binding{reimportBinding(path)}); err != nil {
		t.Fatal(err)
	}
	if got := deleted(); len(got) != 0 {
		t.Fatalf("deleted %v, want nothing", got)
	}
}

// Grabbing the same release again re-binds the broken file under a new
// download ID. That is not a replacement.
func TestRegrabOfSameFileDoesNotCompleteJob(t *testing.T) {
	service := newFileScopeService(t, t.TempDir())
	pack := packBindings(t, service, "pack-download", 3)
	job, err := service.Reacquire(Request{EntryID: "pack-entry", FileID: pack[1].EntryFileID, Cause: CauseStream})
	if err != nil {
		t.Fatal(err)
	}
	waitForJobStatus(t, service, job.ID, StatusWaitingForImport)

	regrab := pack[1]
	regrab.DownloadID = "pack-download-again"
	regrab.ArrFileID = 300
	if err := service.UpsertBinding(regrab); err != nil {
		t.Fatal(err)
	}
	time.Sleep(100 * time.Millisecond)
	if current, _ := service.Job(job.ID); current.Status != StatusWaitingForImport {
		t.Fatalf("job status = %s after a re-grab of the same file, want %s", current.Status, StatusWaitingForImport)
	}
}

func TestTargetedIndexSchedulesFollowUps(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		ctx, cancel := context.WithCancel(t.Context())
		indexer := NewIndexer(nil, nil, nil, "")
		indexer.ctx = ctx
		defer func() { cancel(); indexer.wg.Wait() }()

		first := indexRequest{arrName: "sonarr", entryID: "pack", version: 5}
		indexer.scheduleFollowUp(ctx, first)
		time.Sleep(targetedFollowUps[0] - time.Second)
		synctest.Wait()
		if len(queuedRequests(indexer)) != 0 {
			t.Fatal("follow-up ran before its delay")
		}
		time.Sleep(2 * time.Second)
		synctest.Wait()
		queue := queuedRequests(indexer)
		if len(queue) != 1 || queue[0].entryID != "pack" || queue[0].followUp != 1 || queue[0].version == 0 {
			t.Fatalf("queue = %#v, want one follow-up with a fresh version", queue)
		}
		if indexer.coveredByRefresh(queue[0]) {
			t.Fatal("follow-up counted as covered by an earlier refresh")
		}

		indexer.scheduleFollowUp(ctx, indexRequest{arrName: "sonarr", entryID: "last", followUp: len(targetedFollowUps)})
		time.Sleep(time.Hour)
		synctest.Wait()
		if len(queuedRequests(indexer)) != 1 {
			t.Fatalf("queued %d requests, want no follow-up after the last one", len(queuedRequests(indexer)))
		}
	})
}

func TestFollowUpIndexWithoutMatchIsNotRetried(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		arrs := arr.New()
		arrs.AddOrUpdate(arr.Arr{Name: "sonarr", Host: "http://127.0.0.1:1", Token: "secret", Type: arr.Sonarr})
		ctx, cancel := context.WithCancel(t.Context())
		indexer := &Indexer{arrs: arrs, catalog: fixedManagedCatalog(nil), writer: &recordingBindingWriter{}, pending: map[string]struct{}{}, covered: map[string]uint64{}, wake: make(chan struct{}, 1)}
		indexer.ctx = ctx
		defer func() { cancel(); indexer.wg.Wait() }()

		indexer.handle(ctx, indexRequest{arrName: "sonarr", entryID: "gone", followUp: 1, version: 1})
		time.Sleep(time.Hour)
		synctest.Wait()
		if len(queuedRequests(indexer)) != 0 {
			t.Fatalf("follow-up queued %#v, want no retry", queuedRequests(indexer))
		}

		// A first pass without a match still retries.
		indexer.handle(ctx, indexRequest{arrName: "sonarr", entryID: "new", version: 2})
		time.Sleep(targetedIndexBackoff[0] + time.Second)
		synctest.Wait()
		if len(queuedRequests(indexer)) != 1 {
			t.Fatalf("first pass queued %d retries, want 1", len(queuedRequests(indexer)))
		}
	})
}

func queuedRequests(indexer *Indexer) []indexRequest {
	indexer.mu.Lock()
	defer indexer.mu.Unlock()
	return slices.Clone(indexer.queue)
}
