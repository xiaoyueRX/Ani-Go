package downloader

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

func TestPhase85A_GetTransferSnapshotCacheAndSingleflight(t *testing.T) {
	var transferCalls atomic.Int32
	var maindataCalls atomic.Int32
	gate := make(chan struct{})
	started := make(chan struct{}, 1)

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/v2/auth/login":
			_, _ = w.Write([]byte("Ok."))
		case "/api/v2/transfer/info":
			n := transferCalls.Add(1)
			if n == 1 {
				select {
				case started <- struct{}{}:
				default:
				}
				<-gate
			}
			w.Header().Set("Content-Type", "application/json")
			_, _ = fmt.Fprintf(w, `{"connection_status":"connected","dht_nodes":%d,"dl_info_speed":1024,"up_info_speed":512}`, 100+n)
		case "/api/v2/sync/maindata":
			maindataCalls.Add(1)
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"server_state":{"free_space_on_disk":999999}}`))
		case "/api/v2/torrents/stop":
			w.WriteHeader(http.StatusOK)
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	qb := NewQBittorrent(srv.URL, "admin", "admin", "ani-go")
	qb.transferCacheTTL = 5 * time.Second

	// 并发 8 次请求应合并为 1 次上游抓取（singleflight）
	var wg sync.WaitGroup
	results := make([]int, 8)
	for i := 0; i < 8; i++ {
		wg.Add(1)
		go func(idx int) {
			defer wg.Done()
			snap, err := qb.GetTransferSnapshot(context.Background())
			if err != nil {
				t.Errorf("GetTransferSnapshot[%d] err: %v", idx, err)
				return
			}
			results[idx] = snap.DHTNodes
		}(i)
	}
	<-started
	time.Sleep(30 * time.Millisecond)
	close(gate)
	wg.Wait()

	if transferCalls.Load() != 1 || maindataCalls.Load() != 1 {
		t.Fatalf("expected singleflight 1 call, got transfer=%d maindata=%d", transferCalls.Load(), maindataCalls.Load())
	}
	for i, v := range results {
		if v != 101 {
			t.Fatalf("results[%d] = %d, want 101", i, v)
		}
	}

	// TTL 内再次读取命中缓存，且修改返回的指针不污染缓存
	snapCached, err := qb.GetTransferSnapshot(context.Background())
	if err != nil {
		t.Fatalf("cached call err: %v", err)
	}
	if transferCalls.Load() != 1 {
		t.Fatalf("expected cache hit, got transferCalls=%d", transferCalls.Load())
	}
	if snapCached.FreeSpaceBytes == nil || *snapCached.FreeSpaceBytes != 999999 {
		t.Fatalf("unexpected free space: %v", snapCached.FreeSpaceBytes)
	}
	*snapCached.FreeSpaceBytes = 1

	snapCheck, err := qb.GetTransferSnapshot(context.Background())
	if err != nil {
		t.Fatalf("check call err: %v", err)
	}
	if snapCheck.FreeSpaceBytes == nil || *snapCheck.FreeSpaceBytes != 999999 {
		t.Fatalf("cache pointer mutated! got %v", snapCheck.FreeSpaceBytes)
	}

	// 执行 Pause 操作后缓存应立即失效，下一次查询触发刷新
	if err := qb.Pause(context.Background(), "abc123"); err != nil {
		t.Fatalf("Pause failed: %v", err)
	}
	snapFresh, err := qb.GetTransferSnapshot(context.Background())
	if err != nil {
		t.Fatalf("fresh call err: %v", err)
	}
	if transferCalls.Load() != 2 || snapFresh.DHTNodes != 102 {
		t.Fatalf("expected refresh after Pause, calls=%d dht=%d", transferCalls.Load(), snapFresh.DHTNodes)
	}
}

func TestPhase85A_ListInflightInvalidationPreventsStaleCache(t *testing.T) {
	var listCalls atomic.Int32
	gate := make(chan struct{})
	started := make(chan struct{}, 1)

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/v2/auth/login":
			_, _ = w.Write([]byte("Ok."))
		case "/api/v2/torrents/info":
			n := listCalls.Add(1)
			if n == 1 {
				started <- struct{}{}
				<-gate
			}
			w.Header().Set("Content-Type", "application/json")
			_, _ = fmt.Fprintf(w, `[{"hash":"h%d","name":"T%d","state":"downloading","progress":0.5}]`, n, n)
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	qb := NewQBittorrent(srv.URL, "admin", "admin", "ani-go")
	qb.listCacheTTL = 5 * time.Second

	done := make(chan error, 1)
	go func() {
		_, err := qb.List(context.Background())
		done <- err
	}()

	<-started
	// 模拟在 List 飞行期间发生状态变更，使缓存代次递增
	qb.invalidateListCache()
	close(gate)

	if err := <-done; err != nil {
		t.Fatalf("first List err: %v", err)
	}

	// 第二次 List 不应命中被作废的飞行结果，必须重新拉取
	tasks, err := qb.List(context.Background())
	if err != nil {
		t.Fatalf("second List err: %v", err)
	}
	if listCalls.Load() != 2 || len(tasks) != 1 || tasks[0].Hash != "h2" {
		t.Fatalf("expected fresh fetch h2 after inflight invalidation, calls=%d tasks=%+v", listCalls.Load(), tasks)
	}
}
