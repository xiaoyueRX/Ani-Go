package downloader

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/xiaoyueRX/Ani-Go/internal/core"
	"github.com/xiaoyueRX/Ani-Go/internal/database"
)

func boolPtrP60(v bool) *bool    { return &v }
func int64PtrP60(v int64) *int64 { return &v }

func TestPhase60_QBCooldownHealthSnapshotBoundaries(t *testing.T) {
	// Nil receiver returns zero snapshot safely
	var nilQB *QBittorrent
	if snap := nilQB.CooldownHealthSnapshot(); snap.ListCooldownActive || snap.ListCooldownRemainingSec != 0 || snap.ListCooldownSkipped != 0 || snap.SessionRebuildCount != 0 {
		t.Fatalf("expected zero snapshot for nil QBittorrent, got %+v", snap)
	}

	now := time.Date(2026, 12, 29, 12, 0, 0, 0, time.UTC)
	q := NewQBittorrent("http://127.0.0.1:8080", "u", "p", "ani-go")
	q.listNowFunc = func() time.Time { return now }

	// Inactive baseline
	snap := q.CooldownHealthSnapshot()
	if snap.ListCooldownActive || snap.ListCooldownRemainingSec != 0 {
		t.Fatalf("expected inactive baseline, got %+v", snap)
	}

	// Sub-second remaining rounds up to 1s
	q.listMu.Lock()
	q.listCooldownUntil = now.Add(300 * time.Millisecond)
	q.listCooldownSkip = 7
	q.listMu.Unlock()
	q.loginMu.Lock()
	q.sessionRebuildCount = 3
	q.loginMu.Unlock()

	snap = q.CooldownHealthSnapshot()
	if !snap.ListCooldownActive || snap.ListCooldownRemainingSec != 1 || snap.ListCooldownSkipped != 7 || snap.SessionRebuildCount != 3 {
		t.Fatalf("unexpected sub-second snapshot: %+v", snap)
	}

	// Fractional remaining (e.g. 2.4s) rounds up to 3s
	q.listMu.Lock()
	q.listCooldownUntil = now.Add(2400 * time.Millisecond)
	q.listMu.Unlock()
	snap = q.CooldownHealthSnapshot()
	if !snap.ListCooldownActive || snap.ListCooldownRemainingSec != 3 {
		t.Fatalf("expected 3s ceil rounding, got %+v", snap)
	}

	// Exact integer remaining (e.g. 5s) stays 5s
	q.listMu.Lock()
	q.listCooldownUntil = now.Add(5 * time.Second)
	q.listMu.Unlock()
	snap = q.CooldownHealthSnapshot()
	if !snap.ListCooldownActive || snap.ListCooldownRemainingSec != 5 {
		t.Fatalf("expected exact 5s, got %+v", snap)
	}

	// Expired cooldown reports inactive while preserving counters
	now = now.Add(10 * time.Second)
	snap = q.CooldownHealthSnapshot()
	if snap.ListCooldownActive || snap.ListCooldownRemainingSec != 0 || snap.ListCooldownSkipped != 7 || snap.SessionRebuildCount != 3 {
		t.Fatalf("unexpected expired snapshot: %+v", snap)
	}
}

func TestPhase60_QBStageErrorUnwrap(t *testing.T) {
	rootErr := errors.New("connection refused")
	stageErr := &qbStageError{stage: "login", err: rootErr}

	if !errors.Is(stageErr, rootErr) {
		t.Fatalf("errors.Is failed to match wrapped rootErr")
	}
	if stageErr.Unwrap() != rootErr {
		t.Fatalf("Unwrap returned %v, want %v", stageErr.Unwrap(), rootErr)
	}
	if got := stageErr.Error(); got != "connection refused" || qbErrorStage(stageErr, "fallback") != "login" {
		t.Fatalf("unexpected Error() string: %q", got)
	}

	var unwrapped *qbStageError
	wrapped := fmt.Errorf("outer: %w", stageErr)
	if !errors.As(wrapped, &unwrapped) || unwrapped.stage != "login" {
		t.Fatalf("errors.As failed on wrapped qbStageError")
	}
}

func TestPhase60_DynamicDownloaderGetCurrentAndUnwrapInspector(t *testing.T) {
	qb := NewQBittorrent("http://127.0.0.1:8080", "admin", "pass", "anigo-cat")
	stub := &stubBasicDownloader{name: "aria2"}

	dyn := NewDynamicDownloader(nil)
	if dyn.GetCurrent() != nil {
		t.Fatal("expected nil initial current")
	}
	if UnwrapQBHealthInspector(nil) != nil {
		t.Fatal("expected nil inspector for nil downloader")
	}
	if UnwrapQBHealthInspector(dyn) != nil {
		t.Fatal("expected nil inspector for DynamicDownloader(nil)")
	}

	dyn.Swap(stub)
	if dyn.GetCurrent() != stub {
		t.Fatal("GetCurrent did not return swapped stub")
	}
	if UnwrapQBHealthInspector(dyn) != nil {
		t.Fatal("expected nil inspector for non-QB stub")
	}

	dyn.Swap(qb)
	if dyn.GetCurrent() != qb {
		t.Fatal("GetCurrent did not return swapped QBittorrent")
	}
	insp := UnwrapQBHealthInspector(dyn)
	if insp == nil || insp.Category() != "anigo-cat" {
		t.Fatalf("expected unwrapped QBHealthInspector with category anigo-cat, got %v", insp)
	}
	// Direct unwrap without DynamicDownloader
	directInsp := UnwrapQBHealthInspector(qb)
	if directInsp == nil || directInsp.Category() != "anigo-cat" {
		t.Fatalf("expected direct QBHealthInspector, got %v", directInsp)
	}

	// Concurrent Swap + GetCurrent + UnwrapQBHealthInspector under -race
	var wg sync.WaitGroup
	for i := 0; i < 6; i++ {
		wg.Add(1)
		go func(id int) {
			defer wg.Done()
			for j := 0; j < 40; j++ {
				if (id+j)%2 == 0 {
					dyn.Swap(qb)
				} else {
					dyn.Swap(stub)
				}
				_ = dyn.GetCurrent()
				_ = dyn.Name()
				_ = UnwrapQBHealthInspector(dyn)
			}
		}(i)
	}
	wg.Wait()
}

func TestPhase60_SanitizeDiagError(t *testing.T) {
	if got := sanitizeDiagError(nil); got != "" {
		t.Fatalf("expected empty string for nil error, got %q", got)
	}

	credErr := errors.New("GET http://admin:supersecret@127.0.0.1:8080/api/v2/auth/login failed: password=my-pass token=abc12345 sid=XYZ999")
	got := sanitizeDiagError(credErr)
	for _, secret := range []string{"supersecret", "my-pass", "abc12345", "XYZ999"} {
		if strings.Contains(got, secret) {
			t.Fatalf("secret %q leaked in sanitized error: %q", secret, got)
		}
	}
	if !strings.Contains(got, "http://admin:***@127.0.0.1:8080") {
		t.Fatalf("expected URL credentials redacted, got %q", got)
	}

	// Truncation at 240 chars + "..."
	longMsg := strings.Repeat("a", 300)
	trunc := sanitizeDiagError(errors.New(longMsg))
	if len(trunc) != 243 || !strings.HasSuffix(trunc, "...") {
		t.Fatalf("expected 243-char truncated string ending in ..., got len=%d", len(trunc))
	}
}

func TestPhase60_FilterManagedTasksMatrix(t *testing.T) {
	ctx := context.Background()
	tasks := []core.DownloadTask{
		{Hash: "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa", Name: "ByCategory", Category: "ani-go"},
		{Hash: "bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb", Name: "ByTag", Tags: []string{"other", "ani-go"}},
		{Hash: "cccccccccccccccccccccccccccccccccccccccc", Name: "BySubTag", Tags: []string{"anigo-id-42"}},
		{Hash: "dddddddddddddddddddddddddddddddddddddddd", Name: "ByEpisodeDB"},
		{Hash: "eeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeeee", Name: "ByDownloadRecordDB"},
		{Hash: "ffffffffffffffffffffffffffffffffffffffff", Name: "ForeignUnmanaged", Category: "movies", Tags: []string{"personal"}},
	}

	// 1. Non-QB pure unit stub (name != aria2/transmission) returns tasks unmodified
	stubDL := &stubBasicDownloader{name: "custom-mock"}
	if out := FilterManagedTasks(ctx, stubDL, nil, tasks); len(out) != len(tasks) {
		t.Fatalf("expected passthrough for mock stub, got %d/%d", len(out), len(tasks))
	}

	// 2. Real non-QB (aria2) without DB returns tasks unmodified
	ariaStub := &stubBasicDownloader{name: "aria2"}
	if out := FilterManagedTasks(ctx, ariaStub, nil, tasks); len(out) != len(tasks) {
		t.Fatalf("expected passthrough for aria2 with nil db, got %d/%d", len(out), len(tasks))
	}

	// 3. Init in-memory SQLite with episode + download record hashes
	if err := database.Init(":memory:"); err != nil {
		t.Fatalf("init sqlite: %v", err)
	}
	db := database.DB
	if err := db.Create(&database.Episode{
		SubscriptionID: 1,
		Number:         1,
		TorrentHash:    "DDDDDDDDDDDDDDDDDDDDDDDDDDDDDDDDDDDDDDDD",
	}).Error; err != nil {
		t.Fatalf("create episode: %v", err)
	}
	if err := db.Create(&database.DownloadRecord{
		TorrentHash: "EEEEEEEEEEEEEEEEEEEEEEEEEEEEEEEEEEEEEEEE",
	}).Error; err != nil {
		t.Fatalf("create download record: %v", err)
	}

	// 4. QBittorrent (wrapped in DynamicDownloader) filters out ForeignUnmanaged, keeps all 5 managed tasks
	qb := NewQBittorrent("http://127.0.0.1:8080", "u", "p", "ani-go")
	dyn := NewDynamicDownloader(qb)
	filtered := FilterManagedTasks(ctx, dyn, db, tasks)
	if len(filtered) != 5 {
		t.Fatalf("expected 5 managed tasks, got %d: %+v", len(filtered), filtered)
	}
	for _, tk := range filtered {
		if tk.Name == "ForeignUnmanaged" {
			t.Fatal("ForeignUnmanaged task must be filtered out")
		}
	}

	// 5. Real non-QB (transmission) with DB keeps DB-tracked + tagged tasks, drops foreign
	trStub := &stubBasicDownloader{name: "Transmission"}
	filteredTR := FilterManagedTasks(ctx, trStub, db, tasks)
	if len(filteredTR) != 4 {
		// ByTag (ani-go), BySubTag (anigo-id-42), ByEpisodeDB, ByDownloadRecordDB (no configured category)
		t.Fatalf("expected 4 managed tasks for transmission with DB, got %d", len(filteredTR))
	}
}

func TestPhase60_Aria2FileManifestConfirmsSelectedBytes(t *testing.T) {
	makeFile := func(idx int64, length *int64, selected *bool) struct {
		Path      string
		Index     int64  `json:"index,string"`
		Length    *int64 `json:"length,string"`
		Completed *int64 `json:"completedLength,string"`
		Selected  *bool  `json:"selected,string"`
	} {
		return struct {
			Path      string
			Index     int64  `json:"index,string"`
			Length    *int64 `json:"length,string"`
			Completed *int64 `json:"completedLength,string"`
			Selected  *bool  `json:"selected,string"`
		}{
			Path:     fmt.Sprintf("/dl/f%d.mkv", idx),
			Index:    idx,
			Length:   length,
			Selected: selected,
		}
	}

	// 1. Not complete / zero total / total != done -> false
	if (&aria2FileManifest{Status: "active", Total: 100, Done: 100}).confirmsSelectedBytes() {
		t.Fatal("active status must return false")
	}
	if (&aria2FileManifest{Status: "complete", Total: 0, Done: 0}).confirmsSelectedBytes() {
		t.Fatal("zero total must return false")
	}
	if (&aria2FileManifest{Status: "complete", Total: 100, Done: 99}).confirmsSelectedBytes() {
		t.Fatal("mismatched total/done must return false")
	}

	// 2. Nil Selected / nil Length / negative Length -> false
	mBadFile := &aria2FileManifest{
		Status: "complete", Total: 100, Done: 100,
		Files: append((&aria2FileManifest{}).Files, makeFile(1, int64PtrP60(100), nil)),
	}
	if mBadFile.confirmsSelectedBytes() {
		t.Fatal("nil Selected must return false")
	}
	mNegLen := &aria2FileManifest{
		Status: "complete", Total: 100, Done: 100,
		Files: append((&aria2FileManifest{}).Files, makeFile(1, int64PtrP60(-1), boolPtrP60(true))),
	}
	if mNegLen.confirmsSelectedBytes() {
		t.Fatal("negative Length must return false")
	}

	// 3. No selected files or selected > Total -> false
	mNoneSel := &aria2FileManifest{
		Status: "complete", Total: 100, Done: 100,
		Files: append((&aria2FileManifest{}).Files, makeFile(1, int64PtrP60(100), boolPtrP60(false))),
	}
	if mNoneSel.confirmsSelectedBytes() {
		t.Fatal("zero selected bytes must return false")
	}

	// 4. No bitfield/piece metadata: exact selected == Total returns true; partial returns false
	mNoPiecesOK := &aria2FileManifest{
		Status: "complete", Total: 100, Done: 100,
		Files: append((&aria2FileManifest{}).Files,
			makeFile(1, int64PtrP60(100), boolPtrP60(true)),
			makeFile(2, int64PtrP60(50), boolPtrP60(false)),
		),
	}
	if !mNoPiecesOK.confirmsSelectedBytes() {
		t.Fatal("expected true when selected == Total without piece metadata")
	}
	mNoPiecesMismatch := &aria2FileManifest{
		Status: "complete", Total: 120, Done: 120,
		Files: append((&aria2FileManifest{}).Files,
			makeFile(1, int64PtrP60(100), boolPtrP60(true)),
			makeFile(2, int64PtrP60(50), boolPtrP60(false)),
		),
	}
	if mNoPiecesMismatch.confirmsSelectedBytes() {
		t.Fatal("expected false when selected != Total without piece metadata")
	}

	// 5. With piece metadata & bitfield (3 pieces of 100 bytes; total=250; file1=150 selected spans pieces 0..1 -> covered=200)
	mPiecesOK := &aria2FileManifest{
		Status:      "complete",
		Total:       200,
		Done:        200,
		PieceLength: 100,
		NumPieces:   3,
		Bitfield:    "c0", // 11000000 -> pieces 0 and 1 set
		Files: append((&aria2FileManifest{}).Files,
			makeFile(1, int64PtrP60(150), boolPtrP60(true)),
			makeFile(2, int64PtrP60(100), boolPtrP60(false)),
		),
	}
	if !mPiecesOK.confirmsSelectedBytes() {
		t.Fatal("expected true for valid multi-piece bitfield covering selected file")
	}

	// Missing piece 1 bit (0x80 = 10000000) -> false
	mPiecesMissingBit := *mPiecesOK
	mPiecesMissingBit.Bitfield = "80"
	if mPiecesMissingBit.confirmsSelectedBytes() {
		t.Fatal("expected false when required piece bit is 0")
	}

	// Invalid hex bitfield -> false
	mBadHex := *mPiecesOK
	mBadHex.Bitfield = "zz"
	if mBadHex.confirmsSelectedBytes() {
		t.Fatal("expected false for invalid hex bitfield")
	}

	// Wrong bitfield length -> false
	mWrongLen := *mPiecesOK
	mWrongLen.Bitfield = "c000"
	if mWrongLen.confirmsSelectedBytes() {
		t.Fatal("expected false for wrong bitfield length")
	}

	// Wrong NumPieces -> false
	mWrongNumPieces := *mPiecesOK
	mWrongNumPieces.NumPieces = 4
	if mWrongNumPieces.confirmsSelectedBytes() {
		t.Fatal("expected false for inconsistent NumPieces")
	}

	// Non-contiguous file Index -> false
	mBadIndex := &aria2FileManifest{
		Status:      "complete",
		Total:       200,
		Done:        200,
		PieceLength: 100,
		NumPieces:   3,
		Bitfield:    "c0",
		Files: append((&aria2FileManifest{}).Files,
			makeFile(2, int64PtrP60(150), boolPtrP60(true)),
			makeFile(3, int64PtrP60(100), boolPtrP60(false)),
		),
	}
	if mBadIndex.confirmsSelectedBytes() {
		t.Fatal("expected false for non-1-based file Index")
	}
}

func TestPhase60_QB403SessionRebuildAndCooldownWindowRecovery(t *testing.T) {
	var loginCalls atomic.Int32
	var listCalls atomic.Int32
	var failWith500 atomic.Bool

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/v2/auth/login":
			n := loginCalls.Add(1)
			http.SetCookie(w, &http.Cookie{Name: "SID", Value: fmt.Sprintf("sid-%d", n)})
			w.WriteHeader(http.StatusOK)
			_, _ = w.Write([]byte("Ok."))
		case "/api/v2/torrents/info":
			n := listCalls.Add(1)
			if failWith500.Load() {
				w.WriteHeader(http.StatusInternalServerError)
				_, _ = w.Write([]byte("temporary outage"))
				return
			}
			// First torrents/info call returns 403 to trigger session rebuild
			if n == 1 {
				w.WriteHeader(http.StatusForbidden)
				_, _ = w.Write([]byte("Forbidden"))
				return
			}
			w.Header().Set("Content-Type", "application/json")
			_ = json.NewEncoder(w).Encode([]map[string]any{
				{
					"hash":      "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa",
					"name":      "[Sub] Recovered - 01.mkv",
					"size":      1048576,
					"completed": 1048576,
					"progress":  1.0,
					"state":     "uploading",
					"save_path": "/downloads",
					"category":  "ani-go",
				},
			})
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer srv.Close()

	baseNow := time.Date(2026, 12, 29, 13, 0, 0, 0, time.UTC)
	var clockMu sync.Mutex
	curNow := baseNow
	advance := func(d time.Duration) {
		clockMu.Lock()
		curNow = curNow.Add(d)
		clockMu.Unlock()
	}

	qb := NewQBittorrent(srv.URL, "admin", "pass", "ani-go")
	qb.listNowFunc = func() time.Time {
		clockMu.Lock()
		defer clockMu.Unlock()
		return curNow
	}

	// Step 1: First List() hits 403 -> rebuilds session -> retries and succeeds!
	tasks, err := qb.List(context.Background())
	if err != nil {
		t.Fatalf("expected List() to recover after 403 session rebuild, got error: %v", err)
	}
	if len(tasks) != 1 || tasks[0].Hash != "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa" {
		t.Fatalf("unexpected tasks after 403 recovery: %+v", tasks)
	}
	if loginCalls.Load() < 2 {
		t.Fatalf("expected >=2 login calls (initial + 403 rebuild), got %d", loginCalls.Load())
	}
	snap1 := qb.CooldownHealthSnapshot()
	if snap1.SessionRebuildCount < 1 {
		t.Fatalf("expected SessionRebuildCount >= 1 after 403 rebuild, got %+v", snap1)
	}

	// Step 2: Simulate active cooldown window -> List() skips upstream and increments ListCooldownSkipped
	qb.listMu.Lock()
	qb.listCooldownUntil = curNow.Add(30 * time.Second)
	qb.listMu.Unlock()

	beforeListCalls := listCalls.Load()
	_, err = qb.List(context.Background())
	if err == nil {
		t.Fatal("expected error while list cooldown window is active")
	}
	if listCalls.Load() != beforeListCalls {
		t.Fatalf("expected List() to short-circuit during cooldown, upstream calls went %d -> %d", beforeListCalls, listCalls.Load())
	}
	snap2 := qb.CooldownHealthSnapshot()
	if !snap2.ListCooldownActive || snap2.ListCooldownRemainingSec != 30 || snap2.ListCooldownSkipped < 1 {
		t.Fatalf("unexpected active cooldown snapshot: %+v", snap2)
	}

	// Step 3: Advance clock past cooldown window -> List() recovers cleanly
	advance(31 * time.Second)
	tasks, err = qb.List(context.Background())
	if err != nil {
		t.Fatalf("expected List() to recover after cooldown expires, got error: %v", err)
	}
	if len(tasks) != 1 {
		t.Fatalf("expected 1 task after cooldown recovery, got %d", len(tasks))
	}
	snap3 := qb.CooldownHealthSnapshot()
	if snap3.ListCooldownActive || snap3.ListCooldownRemainingSec != 0 {
		t.Fatalf("expected cooldown cleared after recovery, got %+v", snap3)
	}
}

func TestPhase60_ValidateTorrentHashAndDynamicDelegation(t *testing.T) {
	// ValidateTorrentHash valid 40-char SHA-1 and 64-char SHA-256 (with whitespace & uppercase)
	h40 := "  ABCDEF0123456789ABCDEF0123456789ABCDEF01  "
	got40, err := ValidateTorrentHash(h40)
	if err != nil || got40 != strings.ToLower(strings.TrimSpace(h40)) {
		t.Fatalf("expected valid 40-char hash, got %q err=%v", got40, err)
	}
	h64 := strings.Repeat("a1b2c3d4", 8)
	got64, err := ValidateTorrentHash(h64)
	if err != nil || got64 != h64 {
		t.Fatalf("expected valid 64-char hash, got %q err=%v", got64, err)
	}

	invalidHashes := []string{
		"",
		"   ",
		"short",
		strings.Repeat("g", 40), // non-hex
		strings.Repeat("a", 39),
		strings.Repeat("a", 41),
		strings.Repeat("a", 63),
		strings.Repeat("a", 65),
	}
	for _, raw := range invalidHashes {
		if _, err := ValidateTorrentHash(raw); !errors.Is(err, ErrInvalidCleanupRequest) {
			t.Fatalf("expected ErrInvalidCleanupRequest for %q, got %v", raw, err)
		}
	}

	// DynamicDownloader nil current errors on every lifecycle method
	ctx := context.Background()
	dynNil := NewDynamicDownloader(nil)
	if _, err := dynNil.List(ctx); err == nil {
		t.Fatal("expected error from List on nil current")
	}
	if _, err := dynNil.GetStatus(ctx, got40); err == nil {
		t.Fatal("expected error from GetStatus on nil current")
	}
	if err := dynNil.Delete(ctx, got40, false); err == nil {
		t.Fatal("expected error from Delete on nil current")
	}
	if err := dynNil.Pause(ctx, got40); err == nil {
		t.Fatal("expected error from Pause on nil current")
	}
	if err := dynNil.Resume(ctx, got40); err == nil {
		t.Fatal("expected error from Resume on nil current")
	}
	if _, err := dynNil.AddWithID(ctx, core.TorrentItem{}, ""); err == nil {
		t.Fatal("expected error from AddWithID on nil current")
	}

	// DynamicDownloader delegates to non-nil stub cleanly
	stub := &stubBasicDownloader{name: "stub-dl"}
	dyn := NewDynamicDownloader(stub)
	if dyn.Name() != "stub-dl" {
		t.Fatalf("expected stub-dl, got %q", dyn.Name())
	}
	if !dyn.IsAvailable(ctx) {
		t.Fatal("expected IsAvailable=true")
	}
	if _, err := dyn.List(ctx); err != nil {
		t.Fatalf("List delegate error: %v", err)
	}
	if _, err := dyn.GetStatus(ctx, got40); err != nil {
		t.Fatalf("GetStatus delegate error: %v", err)
	}
	if err := dyn.Pause(ctx, got40); err != nil {
		t.Fatalf("Pause delegate error: %v", err)
	}
	if err := dyn.Resume(ctx, got40); err != nil {
		t.Fatalf("Resume delegate error: %v", err)
	}
	if err := dyn.Delete(ctx, got40, true); err != nil {
		t.Fatalf("Delete delegate error: %v", err)
	}
}

func TestPhase60_QBActionEndpoints403SessionRebuild(t *testing.T) {
	var loginCount atomic.Int32
	var pauseHits atomic.Int32
	var resumeHits atomic.Int32
	var deleteHits atomic.Int32

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/v2/auth/login":
			n := loginCount.Add(1)
			http.SetCookie(w, &http.Cookie{Name: "SID", Value: fmt.Sprintf("sid-act-%d", n)})
			w.WriteHeader(http.StatusOK)
			_, _ = w.Write([]byte("Ok."))
		case "/api/v2/torrents/stop", "/api/v2/torrents/pause":
			if pauseHits.Add(1) == 1 {
				w.WriteHeader(http.StatusForbidden)
				return
			}
			w.WriteHeader(http.StatusOK)
		case "/api/v2/torrents/start", "/api/v2/torrents/resume":
			if resumeHits.Add(1) == 1 {
				w.WriteHeader(http.StatusForbidden)
				return
			}
			w.WriteHeader(http.StatusOK)
		case "/api/v2/torrents/delete":
			if deleteHits.Add(1) == 1 {
				w.WriteHeader(http.StatusForbidden)
				return
			}
			w.WriteHeader(http.StatusOK)
		case "/api/v2/app/version":
			w.WriteHeader(http.StatusOK)
			_, _ = w.Write([]byte("v5.0.0"))
		default:
			w.WriteHeader(http.StatusOK)
		}
	}))
	defer srv.Close()

	ctx := context.Background()
	qb := NewQBittorrent(srv.URL, "admin", "secret", "ani-go")
	hash := "1111111111111111111111111111111111111111"

	if err := qb.Pause(ctx, hash); err != nil {
		t.Fatalf("Pause failed after 403 rebuild: %v", err)
	}
	if err := qb.Resume(ctx, hash); err != nil {
		t.Fatalf("Resume failed after 403 rebuild: %v", err)
	}
	if err := qb.Delete(ctx, hash, false); err != nil {
		t.Fatalf("Delete failed after 403 rebuild: %v", err)
	}
	if loginCount.Load() < 3 {
		t.Fatalf("expected >=3 login calls across 403 action rebuilds, got %d", loginCount.Load())
	}
	if snap := qb.CooldownHealthSnapshot(); snap.SessionRebuildCount < 2 {
		t.Fatalf("expected SessionRebuildCount >= 2, got %+v", snap)
	}
}

func TestPhase60_QBIsAvailableAndCategoryContract(t *testing.T) {
	ctx := context.Background()

	// Healthy mock server -> IsAvailable true
	okSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/v2/auth/login":
			http.SetCookie(w, &http.Cookie{Name: "SID", Value: "sid-avail"})
			w.WriteHeader(http.StatusOK)
			_, _ = w.Write([]byte("Ok."))
		case "/api/v2/app/version":
			w.WriteHeader(http.StatusOK)
			_, _ = w.Write([]byte("v4.6.5"))
		default:
			w.WriteHeader(http.StatusOK)
		}
	}))
	defer okSrv.Close()

	qbOK := NewQBittorrent(okSrv.URL, "admin", "pass", "  my-anime-cat  ")
	if qbOK.Name() != "qBittorrent" {
		t.Fatalf("unexpected Name(): %q", qbOK.Name())
	}
	if strings.TrimSpace(qbOK.Category()) != "my-anime-cat" {
		t.Fatalf("unexpected Category(): %q", qbOK.Category())
	}
	if !qbOK.IsAvailable(ctx) {
		t.Fatal("expected IsAvailable() == true against healthy httptest server")
	}

	// Unreachable / 500 server -> IsAvailable false
	badSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusInternalServerError)
	}))
	defer badSrv.Close()

	qbBad := NewQBittorrent(badSrv.URL, "admin", "pass", "ani-go")
	if qbBad.IsAvailable(ctx) {
		t.Fatal("expected IsAvailable() == false against 500 server")
	}
}
