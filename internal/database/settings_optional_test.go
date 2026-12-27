package database

import (
	"bytes"
	"log"
	"strings"
	"testing"

	"github.com/glebarez/sqlite"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
)

func TestGetSettingOptional_SilentOnNotFound(t *testing.T) {
	// nil DB safe
	if v, ok, err := GetSettingOptional(nil, "MISSING"); err != nil || ok || v != "" {
		t.Fatalf("nil db got (%q,%v,%v), want ('',false,nil)", v, ok, err)
	}

	var buf bytes.Buffer
	l := logger.New(log.New(&buf, "", 0), logger.Config{LogLevel: logger.Error})
	db, err := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{Logger: l})
	if err != nil {
		t.Fatalf("open sqlite: %v", err)
	}
	if err := db.AutoMigrate(&Setting{}); err != nil {
		t.Fatalf("migrate: %v", err)
	}

	// Missing key should return found=false without logging "record not found"
	val, found, err := GetSettingOptional(db, "DOES_NOT_EXIST")
	if err != nil || found || val != "" {
		t.Fatalf("missing key got (%q,%v,%v)", val, found, err)
	}
	if strings.Contains(buf.String(), "record not found") {
		t.Fatalf("expected silent lookup, but logged: %s", buf.String())
	}

	// Existing key should return exact value
	if err := db.Create(&Setting{Key: "TMDB_LANGUAGE", Value: "zh-CN"}).Error; err != nil {
		t.Fatalf("seed setting: %v", err)
	}
	val, found, err = GetSettingOptional(db, "TMDB_LANGUAGE")
	if err != nil || !found || val != "zh-CN" {
		t.Fatalf("existing key got (%q,%v,%v), want ('zh-CN',true,nil)", val, found, err)
	}
}
