package mediasync

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"sync/atomic"
	"testing"
	"time"

	"github.com/glebarez/sqlite"
	"github.com/xiaoyueRX/Ani-Go/internal/database"
	"github.com/xiaoyueRX/Ani-Go/internal/metadata"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
)

func newTestDB(t *testing.T) *gorm.DB {
	t.Helper()
	dbPath := filepath.Join(t.TempDir(), "test.db")
	db, err := gorm.Open(sqlite.Open(dbPath), &gorm.Config{
		Logger: logger.Default.LogMode(logger.Silent),
	})
	if err != nil {
		t.Fatalf("打开测试数据库失败: %v", err)
	}
	if err := db.AutoMigrate(&database.Subscription{}, &database.Episode{}, &database.Setting{}, &database.MediaSyncHistory{}); err != nil {
		t.Fatalf("迁移测试数据库失败: %v", err)
	}
	sqlDB, err := db.DB()
	if err == nil {
		t.Cleanup(func() { _ = sqlDB.Close() })
	}
	return db
}

func TestBGMTokenGuardLifecycleAnd401Detection(t *testing.T) {
	db := newTestDB(t)
	var apiHits atomic.Int32
	var validToken atomic.Value
	validToken.Store("good-token-1")

	bgmSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		apiHits.Add(1)
		if r.URL.Path != "/v0/me" {
			http.NotFound(w, r)
			return
		}
		want := "Bearer " + validToken.Load().(string)
		if r.Header.Get("Authorization") != want {
			w.WriteHeader(http.StatusUnauthorized)
			_, _ = w.Write([]byte(`{"title":"Unauthorized"}`))
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"id":42,"username":"demo_user","nickname":"演示用户"}`))
	}))
	defer bgmSrv.Close()

	// 1. 未配置令牌 -> unconfigured 且零网络请求
	provider := metadata.NewBGMTVProvider("", []string{bgmSrv.URL})
	st := CheckBGMToken(context.Background(), db, provider, "manual")
	if st.Status != BGMTokenStatusUnconfigured || st.Configured || apiHits.Load() != 0 {
		t.Fatalf("未配置令牌预期 unconfigured 且不发请求，得到: %+v hits=%d", st, apiHits.Load())
	}

	// 2. 配置有效令牌 -> valid 并持久化
	provider.SetUserToken("good-token-1")
	st = CheckBGMToken(context.Background(), db, provider, "settings_update")
	if st.Status != BGMTokenStatusValid || !st.Configured || st.Username != "demo_user" || st.LastValidAt == nil {
		t.Fatalf("有效令牌预期 valid，得到: %+v", st)
	}
	persisted := LoadBGMTokenStatus(db, true)
	if persisted.Status != BGMTokenStatusValid || persisted.Username != "demo_user" {
		t.Fatalf("持久化状态异常: %+v", persisted)
	}

	// 3. 令牌失效返回 401 -> expired 且保留上次 LastValidAt
	validToken.Store("rotated-token-2")
	st = CheckBGMToken(context.Background(), db, provider, "scheduled")
	if st.Status != BGMTokenStatusExpired || st.HTTPStatus != http.StatusUnauthorized || st.LastValidAt == nil {
		t.Fatalf("401 失效预期 expired 并保留 LastValidAt，得到: %+v", st)
	}
	persisted = LoadBGMTokenStatus(db, true)
	if persisted.Status != BGMTokenStatusExpired || persisted.HTTPStatus != http.StatusUnauthorized {
		t.Fatalf("持久化 401 状态异常: %+v", persisted)
	}

	// 4. 热更新为新令牌后立即恢复 valid
	provider.SetUserToken("rotated-token-2")
	st = CheckBGMToken(context.Background(), db, provider, "settings_update")
	if st.Status != BGMTokenStatusValid || st.Username != "demo_user" {
		t.Fatalf("热切换新令牌后预期恢复 valid，得到: %+v", st)
	}
}

func TestFnMediaAdapter_HTTPAPI_And_ReverseAlign(t *testing.T) {
	var alignCalls atomic.Int32
	fnSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch {
		case r.Method == http.MethodPost && r.URL.Path == "/v/api/v1/login":
			var req map[string]string
			_ = json.NewDecoder(r.Body).Decode(&req)
			if req["username"] != "alice" || req["password"] != "secret" {
				w.WriteHeader(http.StatusUnauthorized)
				return
			}
			_, _ = w.Write([]byte(`{"code":0,"data":{"token":"fn-jwt-token"}}`))
		case r.Method == http.MethodGet && r.URL.Path == "/v/api/v1/sys/info":
			if r.Header.Get("Authorization") != "Bearer fn-jwt-token" {
				w.WriteHeader(http.StatusUnauthorized)
				return
			}
			_, _ = w.Write([]byte(`{"code":0,"data":{"server_name":"FN-Media-Test","version":"1.9.2"}}`))
		case r.Method == http.MethodGet && r.URL.Path == "/v/api/v1/play/list":
			if r.Header.Get("Authorization") != "Bearer fn-jwt-token" {
				w.WriteHeader(http.StatusUnauthorized)
				return
			}
			_, _ = w.Write([]byte(`{
				"code": 0,
				"data": {
					"list": [
						{"series_title":"葬送的芙莉莲","season":1,"episode":1,"watched":true,"ts":1420,"duration":1440,"tmdb_id":"209867","updated_at":"2026-12-26T12:00:00Z"},
						{"series_title":"葬送的芙莉莲","season":1,"episode":2,"watched":false,"ts":1300,"duration":1440,"tmdb_id":"209867"},
						{"series_title":"葬送的芙莉莲","season":1,"episode":3,"watched":false,"ts":200,"duration":1440,"tmdb_id":"209867"}
					]
				}
			}`))
		case r.Method == http.MethodPost && r.URL.Path == "/v/api/v1/play/record":
			alignCalls.Add(1)
			w.WriteHeader(http.StatusOK)
			_, _ = w.Write([]byte(`{"code":0}`))
		default:
			http.NotFound(w, r)
		}
	}))
	defer fnSrv.Close()

	cfg := DefaultConfig()
	cfg.Adapter = AdapterFnMedia
	cfg.URL = fnSrv.URL
	cfg.Username = "alice"
	cfg.Password = "secret"
	cfg.WatchedThreshold = 85

	adapter, err := NewAdapter(cfg, fnSrv.Client())
	if err != nil {
		t.Fatalf("创建 fnmedia 适配器失败: %v", err)
	}

	conn := adapter.TestConnection(context.Background())
	if !conn.OK || conn.Mode != "api" || conn.ServerName != "FN-Media-Test" || conn.Version != "1.9.2" {
		t.Fatalf("飞牛 HTTP API 连通测试失败: %+v", conn)
	}

	watched, err := adapter.FetchWatchedEpisodes(context.Background())
	if err != nil {
		t.Fatalf("拉取飞牛已看剧集失败: %v", err)
	}
	if len(watched) != 2 {
		t.Fatalf("期望 2 条已看（E1 显式已看 + E2 90.2%% >= 85%%），实际 %d: %+v", len(watched), watched)
	}
	if watched[0].Source != "fnmedia_api" || watched[0].Episode != 1 || watched[1].Episode != 2 {
		t.Fatalf("解析结果不符合预期: %+v", watched)
	}

	alignRes, err := adapter.AlignWatchedState(context.Background(), []StateAlignItem{
		{SeriesTitle: "葬送的芙莉莲", Season: 1, Episode: 4, Watched: true},
	})
	if err != nil || !alignRes.Supported || alignRes.Applied != 1 || alignCalls.Load() != 1 {
		t.Fatalf("飞牛反向对齐异常: res=%+v err=%v calls=%d", alignRes, err, alignCalls.Load())
	}
}

func TestFnMediaAdapter_ReadOnlySQLiteFallback_NormalizedAndFlat(t *testing.T) {
	// 1. 标准化关联表结构（series + item + item_user_play）+ HTTP API 不可达自动兜底
	joinedDBPath := filepath.Join(t.TempDir(), "fnmedia_joined.db")
	gdb, err := gorm.Open(sqlite.Open(joinedDBPath), &gorm.Config{Logger: logger.Default.LogMode(logger.Silent)})
	if err != nil {
		t.Fatal(err)
	}
	if err := gdb.Exec(`
		CREATE TABLE series (guid TEXT PRIMARY KEY, title TEXT, original_title TEXT);
		CREATE TABLE item (guid TEXT PRIMARY KEY, parent_guid TEXT, title TEXT, season_number INTEGER, episode_number INTEGER, duration INTEGER, tmdb_id TEXT, file_path TEXT);
		CREATE TABLE item_user_play (item_guid TEXT, watched INTEGER, ts INTEGER, duration INTEGER, updated_at TEXT);
		INSERT INTO series VALUES ('s1', '孤独摇滚！', 'ぼっち・ざ・ろっく！');
		INSERT INTO item VALUES ('e1', 's1', '第1集', 1, 1, 1440, '197067', '/TV/Bocchi/S01E01.mkv');
		INSERT INTO item VALUES ('e2', 's1', '第2集', 1, 2, 1440, '197067', '/TV/Bocchi/S01E02.mkv');
		INSERT INTO item VALUES ('e3', 's1', '第3集', 1, 3, 1440, '197067', '/TV/Bocchi/S01E03.mkv');
		INSERT INTO item_user_play VALUES ('e1', 1, 1440, 1440, '2026-12-25T10:00:00Z');
		INSERT INTO item_user_play VALUES ('e2', 0, 1300, 1440, '2026-12-26T10:00:00Z');
		INSERT INTO item_user_play VALUES ('e3', 0, 120, 1440, '2026-12-26T11:00:00Z');
	`).Error; err != nil {
		t.Fatal(err)
	}
	if sqlDB, err := gdb.DB(); err == nil {
		_ = sqlDB.Close()
	}

	// 验证只读打开拒绝任何写操作
	roDB, err := openReadOnlySQLite(joinedDBPath)
	if err != nil {
		t.Fatalf("只读打开 SQLite 失败: %v", err)
	}
	if _, writeErr := roDB.Exec(`INSERT INTO series VALUES ('evil', 'x', 'y')`); writeErr == nil {
		roDB.Close()
		t.Fatal("只读 SQLite 必须硬拒绝写操作")
	}
	roDB.Close()

	// HTTP 500 故障服务器，验证自动回退只读 SQLite
	brokenSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusInternalServerError)
	}))
	defer brokenSrv.Close()

	cfg := DefaultConfig()
	cfg.Adapter = AdapterFnMedia
	cfg.URL = brokenSrv.URL
	cfg.SQLitePath = joinedDBPath
	cfg.WatchedThreshold = 85

	adapter := NewFnMediaAdapter(cfg, brokenSrv.Client())
	conn := adapter.TestConnection(context.Background())
	if !conn.OK || conn.Mode != "sqlite" {
		t.Fatalf("API 故障时预期自动回退只读 SQLite 连通，得到: %+v", conn)
	}

	watched, err := adapter.FetchWatchedEpisodes(context.Background())
	if err != nil {
		t.Fatalf("SQLite 兜底拉取失败: %v", err)
	}
	if len(watched) != 2 || watched[0].SeriesTitle != "孤独摇滚！" || watched[0].Source != "fnmedia_sqlite" {
		t.Fatalf("关联表兜底解析异常: %+v", watched)
	}

	// 仅配置只读 SQLite 时反向写入安全跳过（不碰外部库）
	roOnly := NewFnMediaAdapter(Config{Adapter: AdapterFnMedia, SQLitePath: joinedDBPath, WatchedThreshold: 85}, nil)
	alignRes, err := roOnly.AlignWatchedState(context.Background(), []StateAlignItem{{SeriesTitle: "孤独摇滚！", Season: 1, Episode: 4, Watched: true}})
	if err != nil || alignRes.Supported || alignRes.Skipped != 1 {
		t.Fatalf("只读 SQLite 模式预期跳过反向写入，得到: %+v err=%v", alignRes, err)
	}

	// 2. 扁平表结构 + 文件名 SxxEyy 兜底解析
	flatDBPath := filepath.Join(t.TempDir(), "fnmedia_flat.db")
	fgdb, err := gorm.Open(sqlite.Open(flatDBPath), &gorm.Config{Logger: logger.Default.LogMode(logger.Silent)})
	if err != nil {
		t.Fatal(err)
	}
	if err := fgdb.Exec(`
		CREATE TABLE watched_episodes (title TEXT, file_path TEXT, watched INTEGER, progress REAL);
		INSERT INTO watched_episodes VALUES ('迷宫饭', '/media/DungeonMeshi.S01E07.mkv', 1, 100);
	`).Error; err != nil {
		t.Fatal(err)
	}
	if sqlDB, err := fgdb.DB(); err == nil {
		_ = sqlDB.Close()
	}

	flatAdapter := NewFnMediaAdapter(Config{Adapter: AdapterFnMedia, SQLitePath: flatDBPath, WatchedThreshold: 85}, nil)
	flatWatched, err := flatAdapter.FetchWatchedEpisodes(context.Background())
	if err != nil || len(flatWatched) != 1 || flatWatched[0].Season != 1 || flatWatched[0].Episode != 7 {
		t.Fatalf("扁平表 + SxxEyy 解析异常: %+v err=%v", flatWatched, err)
	}
}

func TestEmbyAndJellyfinAdapters(t *testing.T) {
	for _, kind := range []AdapterType{AdapterEmby, AdapterJellyfin} {
		t.Run(string(kind), func(t *testing.T) {
			var playedPosted atomic.Int32
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if kind == AdapterEmby && r.Header.Get("X-Emby-Token") != "api-key-1" {
					w.WriteHeader(http.StatusUnauthorized)
					return
				}
				if kind == AdapterJellyfin && r.Header.Get("X-MediaBrowser-Token") != "api-key-1" {
					w.WriteHeader(http.StatusUnauthorized)
					return
				}
				w.Header().Set("Content-Type", "application/json")
				switch {
				case r.Method == http.MethodGet && r.URL.Path == "/System/Info":
					_, _ = w.Write([]byte(`{"ServerName":"Home-Media","Version":"10.9.11"}`))
				case r.Method == http.MethodGet && r.URL.Path == "/Users":
					_, _ = w.Write([]byte(`[{"Id":"u-1","Name":"demo_user"}]`))
				case r.Method == http.MethodGet && r.URL.Path == "/Users/u-1/Items":
					if r.URL.Query().Get("SearchTerm") != "" {
						_, _ = w.Write([]byte(`{"TotalRecordCount":1,"Items":[{"Id":"ep-99","SeriesName":"葬送的芙莉莲","ParentIndexNumber":1,"IndexNumber":5}]}`))
						return
					}
					_, _ = w.Write([]byte(`{
						"TotalRecordCount": 1,
						"Items": [{
							"Id": "ep-1",
							"SeriesName": "葬送的芙莉莲",
							"ProductionYear": 2023,
							"ParentIndexNumber": 1,
							"IndexNumber": 3,
							"Path": "/TV/Frieren/S01E03.mkv",
							"ProviderIds": {"Tmdb": "209867"},
							"UserData": {"Played": true, "LastPlayedDate": "2026-12-26T08:00:00Z"}
						}]
					}`))
				case r.Method == http.MethodPost && r.URL.Path == "/Users/u-1/PlayedItems/ep-99":
					playedPosted.Add(1)
					w.WriteHeader(http.StatusOK)
				default:
					http.NotFound(w, r)
				}
			}))
			defer srv.Close()

			cfg := DefaultConfig()
			cfg.Adapter = kind
			cfg.URL = srv.URL
			cfg.Token = "api-key-1"
			cfg.Username = "demo_user"

			adapter, err := NewAdapter(cfg, srv.Client())
			if err != nil {
				t.Fatal(err)
			}

			conn := adapter.TestConnection(context.Background())
			if !conn.OK || conn.ServerName != "Home-Media" || conn.Version != "10.9.11" {
				t.Fatalf("%s 连通测试失败: %+v", kind, conn)
			}

			eps, err := adapter.FetchWatchedEpisodes(context.Background())
			if err != nil || len(eps) != 1 || eps[0].Episode != 3 || eps[0].TMDBID != "209867" {
				t.Fatalf("%s 拉取已看异常: %+v err=%v", kind, eps, err)
			}

			alignRes, err := adapter.AlignWatchedState(context.Background(), []StateAlignItem{
				{SeriesTitle: "葬送的芙莉莲", Season: 1, Episode: 5, Watched: true},
			})
			if err != nil || alignRes.Applied != 1 || playedPosted.Load() != 1 {
				t.Fatalf("%s 反向标记已看失败: %+v err=%v posts=%d", kind, alignRes, err, playedPosted.Load())
			}
		})
	}
}

func TestBidirectionalSync_IdempotencyAnd401Protection(t *testing.T) {
	db := newTestDB(t)
	now := time.Now().UTC()

	sub := database.Subscription{
		TitleCN:          "葬送的芙莉莲",
		Season:           1,
		MetadataProvider: "BGM.tv",
		MetadataID:       "400602",
		TMDBID:           "209867",
	}
	if err := db.Create(&sub).Error; err != nil {
		t.Fatal(err)
	}
	ep1 := database.Episode{SubscriptionID: sub.ID, Season: 1, Number: 1, Status: "organized", FinalPath: "/TV/Frieren/S01E01.mkv", OrganizedAt: &now}
	ep2 := database.Episode{SubscriptionID: sub.ID, Season: 1, Number: 2, Status: "organized", FinalPath: "/TV/Frieren/S01E02.mkv", OrganizedAt: &now}
	if err := db.Create(&ep1).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Create(&ep2).Error; err != nil {
		t.Fatal(err)
	}

	var bgmPutCount atomic.Int32
	var force401 atomic.Bool
	bgmSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if force401.Load() {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		switch {
		case r.Method == http.MethodGet && r.URL.Path == "/v0/users/-/collections/400602/episodes":
			// E1 未看 (type=0)，E2 已在 BGM 看过 (type=2)
			_, _ = w.Write([]byte(`{
				"total": 2,
				"data": [
					{"episode": {"id": 9001, "subject_id": 400602, "type": 0, "ep": 1, "sort": 1, "name_cn": "冒险的终点"}, "type": 0},
					{"episode": {"id": 9002, "subject_id": 400602, "type": 0, "ep": 2, "sort": 2, "name_cn": "那不一定是魔法"}, "type": 2}
				]
			}`))
		case r.Method == http.MethodPost && r.URL.Path == "/v0/users/-/collections/400602":
			w.WriteHeader(http.StatusNoContent)
		case r.Method == http.MethodPut && r.URL.Path == "/v0/users/-/collections/-/episodes/9001":
			bgmPutCount.Add(1)
			w.WriteHeader(http.StatusNoContent)
		default:
			http.NotFound(w, r)
		}
	}))
	defer bgmSrv.Close()

	var fnAlignCalls atomic.Int32
	fnSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch {
		case r.Method == http.MethodGet && r.URL.Path == "/v/api/v1/play/list":
			// 本地飞牛影视已看 E1
			_, _ = w.Write([]byte(`{"code":0,"data":{"list":[{"series_title":"葬送的芙莉莲","season":1,"episode":1,"watched":true,"tmdb_id":"209867"}]}}`))
		case r.Method == http.MethodPost && r.URL.Path == "/v/api/v1/play/record":
			fnAlignCalls.Add(1)
			w.WriteHeader(http.StatusOK)
			_, _ = w.Write([]byte(`{"code":0}`))
		default:
			http.NotFound(w, r)
		}
	}))
	defer fnSrv.Close()

	cfg := DefaultConfig()
	cfg.Adapter = AdapterFnMedia
	cfg.URL = fnSrv.URL
	cfg.Token = "fn-tok"
	cfg.SyncDirection = DirectionBidirectional

	adapter, _ := NewAdapter(cfg, fnSrv.Client())
	bgm := metadata.NewBGMTVProvider("bgm-valid-tok", []string{bgmSrv.URL})

	// 首次双向同步：E1 推到 BGM，E2 从 BGM 拉回本地并回写飞牛
	rep1, err := RunSync(context.Background(), db, cfg, adapter, bgm)
	if err != nil {
		t.Fatalf("首次同步失败: %v", err)
	}
	if rep1.PushedToBGM != 1 || rep1.PulledFromBGM != 1 || rep1.AlignedToMedia != 1 || bgmPutCount.Load() != 1 || fnAlignCalls.Load() != 1 {
		t.Fatalf("首次双向同步结果异常: %+v puts=%d aligns=%d", rep1, bgmPutCount.Load(), fnAlignCalls.Load())
	}

	// 验证本地两集均已标记 Watched=true
	var gotEp1, gotEp2 database.Episode
	db.First(&gotEp1, ep1.ID)
	db.First(&gotEp2, ep2.ID)
	if !gotEp1.Watched || !gotEp2.Watched {
		t.Fatalf("本地剧集 Watched 标记未同步: ep1=%v ep2=%v", gotEp1.Watched, gotEp2.Watched)
	}

	// 第二次运行：严格幂等，绝不重复向 BGM 提交点格子或重复回写飞牛
	rep2, err := RunSync(context.Background(), db, cfg, adapter, bgm)
	if err != nil {
		t.Fatalf("二次同步失败: %v", err)
	}
	if rep2.PushedToBGM != 0 || rep2.SkippedDuplicate != 1 || rep2.AlignedToMedia != 0 || bgmPutCount.Load() != 1 || fnAlignCalls.Load() != 1 {
		t.Fatalf("幂等防重复校验失败: %+v puts=%d aligns=%d", rep2, bgmPutCount.Load(), fnAlignCalls.Load())
	}

	// 模拟同步中途 BGM 401：清除历史并触发新同步，验证自动标记 Token Guard 为 expired
	db.Exec("DELETE FROM media_sync_histories")
	force401.Store(true)
	rep3, err := RunSync(context.Background(), db, cfg, adapter, bgm)
	if err != nil {
		t.Fatalf("401 同步应优雅结束而非返回硬错误: %v", err)
	}
	if rep3.BGMTokenStatus != BGMTokenStatusExpired {
		t.Fatalf("预期报告 BGMTokenStatus=expired，实际: %+v", rep3)
	}
	if st := LoadBGMTokenStatus(db, true); st.Status != BGMTokenStatusExpired {
		t.Fatalf("持久化 Token Guard 未自动转为 expired: %+v", st)
	}
}

func TestConfigSaveAndMasking(t *testing.T) {
	db := newTestDB(t)
	adapterStr := "emby"
	urlStr := "http://localhost:8096/"
	tokStr := "super-secret-key"
	intervalStr := "15m"
	enabled := true

	saved, intervalChanged, err := SaveConfig(db, ConfigUpdate{
		Adapter:      &adapterStr,
		URL:          &urlStr,
		Token:        &tokStr,
		SyncEnabled:  &enabled,
		SyncInterval: &intervalStr,
	})
	if err != nil || !intervalChanged || saved.Adapter != AdapterEmby || saved.URL != "http://localhost:8096" {
		t.Fatalf("保存配置失败: cfg=%+v changed=%v err=%v", saved, intervalChanged, err)
	}

	// 留空 Token 更新其他字段时应保留已有秘钥
	emptyTok := ""
	newURL := "http://localhost:8097"
	saved2, _, err := SaveConfig(db, ConfigUpdate{URL: &newURL, Token: &emptyTok})
	if err != nil || saved2.Token != "super-secret-key" || saved2.URL != "http://localhost:8097" {
		t.Fatalf("留空秘钥应保留原值: cfg=%+v err=%v", saved2, err)
	}

	view := saved2.ToView(db)
	if !view.TokenConfigured || view.PasswordConfigured {
		t.Fatalf("脱敏视图配置标记异常: %+v", view)
	}
}
