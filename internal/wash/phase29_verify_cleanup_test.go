package wash

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/glebarez/sqlite"
	"github.com/xiaoyueRX/Ani-Go/internal/database"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
)

func openWashMemDB(t *testing.T) *gorm.DB {
	t.Helper()
	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{
		Logger: logger.Default.LogMode(logger.Silent),
	})
	if err != nil {
		t.Fatalf("open sqlite memory db: %v", err)
	}
	if err := db.AutoMigrate(&database.Setting{}, &database.Episode{}, &database.WashAuditLog{}); err != nil {
		t.Fatalf("automigrate wash tables: %v", err)
	}
	return db
}

func TestHasValidVideoHeaderAndVerifyMediaFile(t *testing.T) {
	// Container header unit matrix
	cases := []struct {
		ext  string
		head []byte
		want bool
	}{
		{".mkv", []byte{0x1A, 0x45, 0xDF, 0xA3, 0x9F}, true},
		{".webm", []byte{0x1A, 0x45, 0xDF, 0xA3, 0x9F}, true},
		{".mkv", []byte{0x00, 0x01, 0x02, 0x03}, false},
		{".mp4", []byte{0x00, 0x00, 0x00, 0x20, 'f', 't', 'y', 'p', 'i', 's', 'o', 'm'}, true},
		{".mov", []byte{0x00, 0x00, 0x00, 0x10, 'm', 'o', 'o', 'v'}, true},
		{".m4v", []byte{0x00, 0x00, 0x00, 0x10, 'b', 'a', 'd', 'x'}, false},
		{".mp4", []byte{0x00, 0x01, 0x02}, false},
		{".avi", append([]byte("RIFF\x00\x00\x00\x00"), []byte("AVI ")...), true},
		{".avi", append([]byte("RIFF\x00\x00\x00\x00"), []byte("WAVE")...), false},
		{".ts", []byte{0x47, 0x40, 0x00, 0x10}, true},
		{".m2ts", []byte{0x00, 0x00, 0x00, 0x00, 0x47, 0x40}, true},
		{".flv", []byte("FLV\x01\x05"), true},
		{".rmvb", []byte(".RMF\x00\x00"), true},
		{".wmv", []byte{0x30, 0x26, 0xB2, 0x75, 0x8E}, true},
		{".ogv", []byte("<!DOCTYPE html><html>"), false},
		{".ogv", []byte("OggS\x00\x02"), true},
	}
	for _, tc := range cases {
		if got := hasValidVideoHeader(tc.ext, tc.head); got != tc.want {
			t.Errorf("hasValidVideoHeader(%q) = %v, want %v", tc.ext, got, tc.want)
		}
	}

	dir := t.TempDir()
	// Empty path & unsupported ext & missing file & directory
	if _, err := VerifyMediaFile("", VerifyOptions{}); !errors.Is(err, ErrMediaVerifyFailed) {
		t.Fatalf("expected ErrMediaVerifyFailed for empty path, got %v", err)
	}
	if _, err := VerifyMediaFile(filepath.Join(dir, "a.txt"), VerifyOptions{}); !errors.Is(err, ErrMediaVerifyFailed) {
		t.Fatalf("expected ErrMediaVerifyFailed for non-video ext, got %v", err)
	}
	if _, err := VerifyMediaFile(filepath.Join(dir, "missing.mkv"), VerifyOptions{}); !errors.Is(err, ErrMediaVerifyFailed) {
		t.Fatalf("expected ErrMediaVerifyFailed for missing file, got %v", err)
	}
	subDir := filepath.Join(dir, "folder.mkv")
	if err := os.Mkdir(subDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if _, err := VerifyMediaFile(subDir, VerifyOptions{}); !errors.Is(err, ErrMediaVerifyFailed) {
		t.Fatalf("expected ErrMediaVerifyFailed for dir, got %v", err)
	}

	// Zero-byte file
	emptyFile := filepath.Join(dir, "empty.mkv")
	_ = os.WriteFile(emptyFile, nil, 0o644)
	if _, err := VerifyMediaFile(emptyFile, VerifyOptions{MinFileSizeBytes: 1}); !errors.Is(err, ErrMediaVerifyFailed) {
		t.Fatalf("expected ErrMediaVerifyFailed for 0-byte file, got %v", err)
	}

	// All-zero header
	zeroFile := filepath.Join(dir, "zero.mkv")
	_ = os.WriteFile(zeroFile, make([]byte, 64), 0o644)
	if _, err := VerifyMediaFile(zeroFile, VerifyOptions{MinFileSizeBytes: 16}); !errors.Is(err, ErrMediaVerifyFailed) {
		t.Fatalf("expected ErrMediaVerifyFailed for all-zero header, got %v", err)
	}

	// Bad header
	badFile := filepath.Join(dir, "bad.mkv")
	_ = os.WriteFile(badFile, []byte("NOT_AN_EBML_HEADER_AT_ALL"), 0o644)
	if _, err := VerifyMediaFile(badFile, VerifyOptions{MinFileSizeBytes: 16}); !errors.Is(err, ErrMediaVerifyFailed) {
		t.Fatalf("expected ErrMediaVerifyFailed for bad header, got %v", err)
	}

	// Valid MKV > 4096 bytes (exercises tail read) + ExpectedSize mismatch & match
	validFile := filepath.Join(dir, "valid.mkv")
	buf := make([]byte, 8192)
	copy(buf, []byte{0x1A, 0x45, 0xDF, 0xA3, 0x9F, 0x42, 0x86, 0x81, 0x01, 0x42, 0xF7, 0x81})
	buf[8191] = 0xAA
	if err := os.WriteFile(validFile, buf, 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := VerifyMediaFile(validFile, VerifyOptions{MinFileSizeBytes: 1024, ExpectedSize: 100}); !errors.Is(err, ErrMediaVerifyFailed) {
		t.Fatalf("expected ErrMediaVerifyFailed for ExpectedSize mismatch, got %v", err)
	}
	info, err := VerifyMediaFile(validFile, VerifyOptions{MinFileSizeBytes: 1024, ExpectedSize: int64(len(buf))})
	if err != nil || info.Size() != int64(len(buf)) {
		t.Fatalf("expected valid MKV verification to pass, got info=%v err=%v", info, err)
	}
}

func TestProcessDueCleanups_CleanupAndCancelAudit(t *testing.T) {
	now := time.Date(2026, 12, 28, 12, 0, 0, 0, time.UTC)
	if _, err := ProcessDueCleanups(context.Background(), nil, nil, now); !errors.Is(err, ErrDatabaseUnavailable) {
		t.Fatalf("expected ErrDatabaseUnavailable, got %v", err)
	}
	if _, err := CleanupAuditEntry(context.Background(), nil, nil, 1, now); !errors.Is(err, ErrDatabaseUnavailable) {
		t.Fatalf("expected ErrDatabaseUnavailable, got %v", err)
	}
	if _, err := CancelAuditCleanup(context.Background(), nil, 1, ""); !errors.Is(err, ErrDatabaseUnavailable) {
		t.Fatalf("expected ErrDatabaseUnavailable, got %v", err)
	}

	db := openWashMemDB(t)
	if _, err := CleanupAuditEntry(context.Background(), db, nil, 9999, now); !errors.Is(err, ErrAuditNotFound) {
		t.Fatalf("expected ErrAuditNotFound, got %v", err)
	}
	if _, err := CancelAuditCleanup(context.Background(), db, 9999, ""); !errors.Is(err, ErrAuditNotFound) {
		t.Fatalf("expected ErrAuditNotFound, got %v", err)
	}

	dir := t.TempDir()
	backup1 := filepath.Join(dir, "old1.mkv.bak")
	backup2 := filepath.Join(dir, "old2.mkv.bak")
	_ = os.WriteFile(backup1, []byte("old-1"), 0o644)
	_ = os.WriteFile(backup2, []byte("old-2"), 0o644)

	dueTime := now.Add(-time.Minute)
	entryOK := database.WashAuditLog{
		Status:         StatusPendingCleanup,
		BackupFilePath: backup1,
		OldTorrentHash: "hash-ok",
		CleanupAfter:   &dueTime,
	}
	db.Create(&entryOK)

	dlOK := &stubDownloader{}
	cleaned, err := ProcessDueCleanups(context.Background(), db, dlOK, now)
	if err != nil || cleaned != 1 {
		t.Fatalf("expected 1 cleaned entry, got cleaned=%d err=%v", cleaned, err)
	}
	if fileExists(backup1) {
		t.Fatal("expected backup1 deleted")
	}

	// Retry backoff & auto-cancel at retry 5/5
	entryRetry := database.WashAuditLog{
		Status:         StatusPendingCleanup,
		OldTorrentHash: "hash-fail-1",
		CleanupAfter:   &dueTime,
	}
	entryMaxRetry := database.WashAuditLog{
		Status:         StatusPendingCleanup,
		OldTorrentHash: "hash-fail-5",
		ErrorMsg:       "[retry 4/5] prev failure",
		CleanupAfter:   &dueTime,
	}
	db.Create(&entryRetry)
	db.Create(&entryMaxRetry)
	dlFail := &stubDownloader{deleteErr: errors.New("qb offline")}
	cleaned, err = ProcessDueCleanups(context.Background(), db, dlFail, now)
	if err == nil || cleaned != 0 {
		t.Fatalf("expected failure on due cleanup with failing downloader, got cleaned=%d err=%v", cleaned, err)
	}
	var refreshedRetry, refreshedMax database.WashAuditLog
	db.First(&refreshedRetry, entryRetry.ID)
	db.First(&refreshedMax, entryMaxRetry.ID)
	if parseCleanupRetryCount(refreshedRetry.ErrorMsg) != 1 || refreshedRetry.CleanupAfter == nil || !refreshedRetry.CleanupAfter.After(now) {
		t.Fatalf("expected retry 1/5 with future backoff, got %+v", refreshedRetry)
	}
	if !refreshedMax.CleanupCancelled || parseCleanupRetryCount(refreshedMax.ErrorMsg) != 5 {
		t.Fatalf("expected retry 5/5 auto-cancelled, got %+v", refreshedMax)
	}

	// CleanupAuditEntry on already cancelled -> ErrAuditNotPending
	if _, err := CleanupAuditEntry(context.Background(), db, dlOK, entryMaxRetry.ID, now); !errors.Is(err, ErrAuditNotPending) {
		t.Fatalf("expected ErrAuditNotPending, got %v", err)
	}

	// CleanupAuditEntry success
	entryManual := database.WashAuditLog{
		Status:         StatusPendingCleanup,
		BackupFilePath: backup2,
		CleanupAfter:   &dueTime,
	}
	db.Create(&entryManual)
	if res, err := CleanupAuditEntry(context.Background(), db, dlOK, entryManual.ID, now); err != nil || res.Status != StatusCleaned {
		t.Fatalf("expected CleanupAuditEntry cleaned, got res=%+v err=%v", res, err)
	}

	// CancelAuditCleanup default reason + non-pending rejection
	entryCancel := database.WashAuditLog{Status: StatusPendingCleanup, CleanupAfter: &dueTime}
	db.Create(&entryCancel)
	cancelled, err := CancelAuditCleanup(context.Background(), db, entryCancel.ID, "")
	if err != nil || !cancelled.CleanupCancelled || cancelled.Status != StatusUpgraded || cancelled.Reason == "" {
		t.Fatalf("unexpected CancelAuditCleanup result: %+v err=%v", cancelled, err)
	}
	if _, err := CancelAuditCleanup(context.Background(), db, entryCancel.ID, "again"); !errors.Is(err, ErrAuditNotPending) {
		t.Fatalf("expected ErrAuditNotPending on second cancel, got %v", err)
	}
}

func TestCopyFileWithSync_RetryCount_ExtractRevision_ValidateOverride(t *testing.T) {
	dir := t.TempDir()
	src := filepath.Join(dir, "src.bin")
	dst := filepath.Join(dir, "dst.bin")
	data := []byte("hello-wash-copy-sync-payload")
	if err := os.WriteFile(src, data, 0o644); err != nil {
		t.Fatal(err)
	}
	if err := copyFileWithSync(context.Background(), src, dst); err != nil {
		t.Fatalf("copyFileWithSync failed: %v", err)
	}
	got, err := os.ReadFile(dst)
	if err != nil || string(got) != string(data) {
		t.Fatalf("copied file mismatch: got=%q err=%v", string(got), err)
	}

	// Cancelled context removes partial dst
	cancelCtx, cancel := context.WithCancel(context.Background())
	cancel()
	dstCancel := filepath.Join(dir, "cancel.bin")
	if err := copyFileWithSync(cancelCtx, src, dstCancel); err == nil {
		t.Fatal("expected cancelled context error")
	}
	if fileExists(dstCancel) {
		t.Fatal("expected cancelled dst removed")
	}

	// parseCleanupRetryCount
	if parseCleanupRetryCount("") != 0 || parseCleanupRetryCount("plain err") != 0 || parseCleanupRetryCount("[retry 3/5] boom") != 3 || parseCleanupRetryCount("[retry 0/5] bad") != 0 {
		t.Fatal("parseCleanupRetryCount returned unexpected value")
	}

	// extractRevision
	if extractRevision("[ANi] Show - 01v2 [1080p].mkv") != 2 || extractRevision("[ANi] Show - 01v3.mkv") != 3 || extractRevision("[ANi] Show - 01.mkv") != 1 {
		t.Fatal("extractRevision returned unexpected value")
	}

	// ValidateOverride boundaries
	if err := ValidateOverride(nil); err != nil {
		t.Fatalf("ValidateOverride(nil) should be nil, got %v", err)
	}
	badPolicy := "invalid"
	neg := -1
	huge := 100001
	neg64 := int64(-10)
	badStep := 1001
	for _, ov := range []*SubscriptionOverride{
		{CleanupPolicy: &badPolicy},
		{MinScoreDelta: &huge},
		{CleanupDelayHours: &neg},
		{MinFileSizeBytes: &neg64},
		{VersionStepScore: &badStep},
	} {
		if err := ValidateOverride(ov); !errors.Is(err, ErrInvalidConfig) {
			t.Fatalf("expected ErrInvalidConfig for %+v, got %v", ov, err)
		}
	}
	if !(&SubscriptionOverride{}).IsEmpty() {
		t.Fatal("expected empty SubscriptionOverride.IsEmpty() == true")
	}
}

func TestPhase29ConfigPersistenceAndHelpers(t *testing.T) {
	// LoadGlobalConfig / SaveGlobalConfig boundaries
	cfgNil, err := LoadGlobalConfig(nil)
	if err != nil || cfgNil.CleanupPolicy == "" {
		t.Fatalf("LoadGlobalConfig(nil) failed: cfg=%+v err=%v", cfgNil, err)
	}
	if _, err := SaveGlobalConfig(nil, DefaultConfig()); !errors.Is(err, ErrDatabaseUnavailable) {
		t.Fatalf("expected ErrDatabaseUnavailable on SaveGlobalConfig(nil), got %v", err)
	}
	db := openWashMemDB(t)
	badCfg := DefaultConfig()
	badCfg.CleanupPolicy = "bad-policy"
	if _, err := SaveGlobalConfig(db, badCfg); !errors.Is(err, ErrInvalidConfig) {
		t.Fatalf("expected ErrInvalidConfig on invalid SaveGlobalConfig, got %v", err)
	}
	validCfg := DefaultConfig()
	validCfg.Enabled = true
	validCfg.MinScoreDelta = 25
	if _, err := SaveGlobalConfig(db, validCfg); err != nil {
		t.Fatalf("SaveGlobalConfig valid failed: %v", err)
	}
	loaded, err := LoadGlobalConfig(db)
	if err != nil || !loaded.Enabled || loaded.MinScoreDelta != 25 {
		t.Fatalf("LoadGlobalConfig mismatch: %+v err=%v", loaded, err)
	}

	// MergeOverride full field coverage
	enabled := false
	policy := CleanupPolicyImmediate
	delta := 50
	delay := 12
	minBytes := int64(2048)
	step := 15
	ov := &SubscriptionOverride{
		Enabled:           &enabled,
		CleanupPolicy:     &policy,
		MinScoreDelta:     &delta,
		CleanupDelayHours: &delay,
		MinFileSizeBytes:  &minBytes,
		VersionStepScore:  &step,
		SubgroupWeights:   []WeightedRule{{Name: "ANi", Score: 100}},
		SourceWeights:     []WeightedRule{{Name: "BD", Score: 80}},
		ResolutionWeights: []WeightedRule{{Name: "1080p", Score: 50}},
		CodecWeights:      []WeightedRule{{Name: "HEVC", Score: 30}},
		SubtitleWeights:   []WeightedRule{{Name: "CHS", Score: 40}},
	}
	if ov.IsEmpty() {
		t.Fatal("expected non-empty override")
	}
	merged := MergeOverride(loaded, ov)
	if merged.Enabled || merged.CleanupPolicy != CleanupPolicyImmediate || merged.MinScoreDelta != 50 || merged.CleanupDelayHours != 12 || merged.MinFileSizeBytes != 2048 || merged.VersionStepScore != 15 {
		t.Fatalf("MergeOverride mismatch: %+v", merged)
	}

	// RecordDryRun nil DB & helper edge cases
	if _, err := RecordDryRun(context.Background(), nil, database.Subscription{}, database.Episode{}, "", "", "", Decision{}, DefaultConfig()); !errors.Is(err, ErrDatabaseUnavailable) {
		t.Fatalf("expected ErrDatabaseUnavailable on RecordDryRun(nil), got %v", err)
	}
	if fileExists("") || pathsReferSameLocation("", "/tmp/a") || samePhysicalFile("", "/tmp/a") {
		t.Fatal("expected false for empty path helpers")
	}
	if err := syncDir(""); err != nil {
		t.Fatalf("syncDir empty should be nil, got %v", err)
	}
	if err := copyFileWithSync(context.Background(), filepath.Join(t.TempDir(), "nonexistent.bin"), filepath.Join(t.TempDir(), "out.bin")); err == nil {
		t.Fatal("expected error when copying nonexistent src")
	}
	if _, err := ParseSubscriptionOverride("{bad-json"); err == nil {
		t.Fatal("expected error for malformed override json")
	}
	if err := ValidateOverride(&SubscriptionOverride{SubgroupWeights: []WeightedRule{{Name: "", Score: 10}}}); !errors.Is(err, ErrInvalidConfig) {
		t.Fatalf("expected ErrInvalidConfig for empty rule name, got %v", err)
	}
}
