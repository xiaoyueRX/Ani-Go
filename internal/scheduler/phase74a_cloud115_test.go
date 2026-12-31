package scheduler

import (
	"testing"

	"github.com/xiaoyueRX/Ani-Go/internal/cloud115"
	"github.com/xiaoyueRX/Ani-Go/internal/database"
)

func TestPhase74A_SchedulerLoadCloud115StrmConfigSafeFallback(t *testing.T) {
	_, _ = newPhase31Cloud115Scheduler(t, &phase31Cloud115Client{})

	if err := database.DB.Where("key = ?", cloud115.SettingKeyStrmConfig).Assign(database.Setting{
		Key:   cloud115.SettingKeyStrmConfig,
		Value: `{"enabled":true,"preset":"unknown_preset"}`,
	}).FirstOrCreate(&database.Setting{}).Error; err != nil {
		t.Fatal(err)
	}
	got := loadCloud115StrmConfig()
	if got.Enabled || got.AutoExport || got.Preset != cloud115.StrmPresetOpenList {
		t.Fatalf("expected safe default config on invalid preset, got %+v", got)
	}

	if err := database.DB.Model(&database.Setting{}).
		Where("key = ?", cloud115.SettingKeyStrmConfig).
		Update("value", "not-json").Error; err != nil {
		t.Fatal(err)
	}
	got = loadCloud115StrmConfig()
	if got.Enabled {
		t.Fatalf("expected safe default config on malformed JSON, got %+v", got)
	}
}

func TestPhase74A_Cloud115MaxTaskScanPages(t *testing.T) {
	if cloud115.MaxTaskScanPages != 5 {
		t.Fatalf("expected unified MaxTaskScanPages=5, got %d", cloud115.MaxTaskScanPages)
	}
}
