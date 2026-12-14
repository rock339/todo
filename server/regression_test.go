package main

// 本轮修复的回归测试：限流绕过、墓碑级联、增量分页、批量清理、找回密码限流、鉴权写节流。

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"
)

func newStoreForTest(t *testing.T) (*Store, *User, string) {
	t.Helper()
	store, err := Open(filepath.Join(t.TempDir(), "test.db"))
	if err != nil {
		t.Fatalf("open store: %v", err)
	}
	t.Cleanup(func() { _ = store.Close() })
	user, token, err := store.SetupAdmin("admin@example.com", "password123", "To Do", "test", "127.0.0.1")
	if err != nil {
		t.Fatalf("setup admin: %v", err)
	}
	return store, user, token
}

func postJSON(t *testing.T, url string, payload any, headers map[string]string) *http.Response {
	t.Helper()
	buf := &bytes.Buffer{}
	if err := json.NewEncoder(buf).Encode(payload); err != nil {
		t.Fatalf("encode: %v", err)
	}
	req, err := http.NewRequest(http.MethodPost, url, buf)
	if err != nil {
		t.Fatalf("new request: %v", err)
	}
	req.Header.Set("Content-Type", "application/json")
	for key, value := range headers {
		req.Header.Set(key, value)
	}
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatalf("do: %v", err)
	}
	return res
}

// P0-1：不配置可信代理时，伪造 X-Forwarded-For 不能再改变限流 key。
func TestForgedForwardedForIsRateLimited(t *testing.T) {
	srv := newTestServer(t)
	passed, limited := 0, 0
	for i := 0; i < 25; i++ {
		res := postJSON(t, srv.URL+"/api/auth/login",
			map[string]string{"email": "nobody@example.com", "password": "wrong-password"},
			map[string]string{"X-Forwarded-For": "203.0.113." + strconv.Itoa(i+1)})
		res.Body.Close()
		if res.StatusCode == http.StatusTooManyRequests {
			limited++
		} else {
			passed++
		}
	}
	// 限流窗口是 20 次：前 20 次放行，第 21 次起拦截。
	if passed != 20 || limited != 5 {
		t.Fatalf("forged XFF must not bypass limiter: passed=%d limited=%d", passed, limited)
	}
}

// 配置了可信代理时，从右往左取第一个非可信地址。
func TestTrustedProxyResolvesForwardedChain(t *testing.T) {
	cases := []struct {
		name    string
		remote  string
		headers map[string]string
		want    string
	}{
		{"no proxy configured", "8.8.8.8:1234", map[string]string{"X-Forwarded-For": "1.2.3.4"}, "8.8.8.8"},
		{"untrusted peer ignores header", "8.8.8.8:1234", map[string]string{"X-Forwarded-For": "10.0.0.1"}, "8.8.8.8"},
		{"trusted peer uses rightmost public", "10.0.0.5:1234", map[string]string{"X-Forwarded-For": "1.2.3.4, 203.0.113.9"}, "203.0.113.9"},
		{"trusted chain skips trusted hops", "10.0.0.5:1234", map[string]string{"X-Forwarded-For": "198.51.100.7, 192.168.1.2, 10.0.0.9"}, "198.51.100.7"},
		{"x-real-ip fallback", "10.0.0.5:1234", map[string]string{"X-Real-IP": "198.51.100.8"}, "198.51.100.8"},
		{"trusted peer without headers", "10.0.0.5:1234", map[string]string{}, "10.0.0.5"},
	}
	trusted := newProxyResolver("10.0.0.0/8, 192.168.0.0/16")
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			req := httptest.NewRequest(http.MethodGet, "/", nil)
			req.RemoteAddr = tc.remote
			for key, value := range tc.headers {
				req.Header.Set(key, value)
			}
			got := trusted.clientIP(req)
			if got != tc.want {
				t.Fatalf("clientIP = %q, want %q", got, tc.want)
			}
		})
	}
	// 未配置可信代理时，任何转发头都必须被忽略。
	empty := newProxyResolver("")
	req := httptest.NewRequest(http.MethodGet, "/", nil)
	req.RemoteAddr = "10.0.0.5:1234"
	req.Header.Set("X-Forwarded-For", "1.2.3.4")
	if got := empty.clientIP(req); got != "10.0.0.5" {
		t.Fatalf("empty trusted list must ignore XFF, got %q", got)
	}
}

// P0-2：删除清单必须级联删除任务，库里不能残留孤儿行。
func TestListTombstoneCascadesToTasks(t *testing.T) {
	store, user, _ := newStoreForTest(t)
	seed := SyncRequest{
		Cursor: 0, BatchID: "seed",
		Changes: SyncChanges{
			Lists: []List{
				{ID: "l1", Name: "工作", CreatedAt: 1000, UpdatedAt: 1000},
				{ID: "l2", Name: "生活", CreatedAt: 1000, UpdatedAt: 1000},
			},
			Tasks: []Task{
				{ID: "t1", ListID: "l1", Title: "写周报", CreatedAt: 1000, UpdatedAt: 1000},
				{ID: "t2", ListID: "l1", Title: "评审", CreatedAt: 1000, UpdatedAt: 1000},
				{ID: "t3", ListID: "l2", Title: "买菜", CreatedAt: 1000, UpdatedAt: 1000},
			},
		},
	}
	resp, err := store.Sync(user.ID, &seed)
	if err != nil {
		t.Fatalf("seed: %v", err)
	}

	del := SyncRequest{
		Cursor: resp.Cursor, BatchID: "del",
		Changes: SyncChanges{Tombstones: []Tombstone{{Entity: "list", ID: "l1", DeletedAt: 5000}}},
	}
	if _, err := store.Sync(user.ID, &del); err != nil {
		t.Fatalf("delete list: %v", err)
	}
	stats, err := store.Stats()
	if err != nil {
		t.Fatalf("stats: %v", err)
	}
	if stats["lists"] != 1 {
		t.Fatalf("lists = %d, want 1", stats["lists"])
	}
	if stats["tasks"] != 1 {
		t.Fatalf("tasks = %d, want 1 (only t3 survives)", stats["tasks"])
	}

	// 其它客户端能从增量里直接看到任务墓碑，一轮收敛。
	resp, err = store.Sync(user.ID, &SyncRequest{Cursor: 0, BatchID: "pull"})
	if err != nil {
		t.Fatalf("pull: %v", err)
	}
	if len(resp.Tasks) != 1 || resp.Tasks[0].ID != "t3" {
		t.Fatalf("unexpected tasks: %+v", resp.Tasks)
	}
	tombs := map[string]string{}
	for _, tomb := range resp.Tombstones {
		tombs[tomb.Entity+":"+tomb.ID] = "1"
	}
	for _, want := range []string{"list:l1", "task:t1", "task:t2"} {
		if tombs[want] == "" {
			t.Fatalf("missing tombstone %s in %+v", want, resp.Tombstones)
		}
	}
	if tombs["task:t3"] != "" || tombs["list:l2"] != "" {
		t.Fatalf("unrelated entities must not be tombstoned: %+v", resp.Tombstones)
	}
}

// 现存旧库里的孤儿任务在启动时被清理。
func TestRepairOrphanTasksOnOpen(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "orphan.db")
	store, err := Open(path)
	if err != nil {
		t.Fatalf("open: %v", err)
	}
	user, _, err := store.SetupAdmin("a@b.co", "password123", "x", "ua", "1.2.3.4")
	if err != nil {
		t.Fatalf("setup: %v", err)
	}
	if _, err := store.Sync(user.ID, &SyncRequest{Cursor: 0, BatchID: "s", Changes: SyncChanges{
		Lists: []List{{ID: "l1", Name: "n", CreatedAt: 1, UpdatedAt: 1}},
		Tasks: []Task{{ID: "t1", ListID: "l1", Title: "x", CreatedAt: 1, UpdatedAt: 1}},
	}}); err != nil {
		t.Fatalf("sync: %v", err)
	}
	// 模拟旧版本留下的孤儿行：直接把清单删掉，不碰任务。
	if _, err := store.db.Exec(`DELETE FROM lists`); err != nil {
		t.Fatalf("simulate legacy orphan: %v", err)
	}
	if err := store.Close(); err != nil {
		t.Fatalf("close: %v", err)
	}

	reopened, err := Open(path)
	if err != nil {
		t.Fatalf("reopen: %v", err)
	}
	defer reopened.Close()
	var count int
	if err := reopened.db.QueryRow(`SELECT COUNT(*) FROM tasks`).Scan(&count); err != nil {
		t.Fatalf("count: %v", err)
	}
	if count != 0 {
		t.Fatalf("orphan tasks = %d, want 0", count)
	}
}

// P1：单次增量超过 maxSyncDeltaRows 时按 cursor 分页，客户端能完整拉全且不重复。
func TestSyncDeltaIsPaged(t *testing.T) {
	store, user, _ := newStoreForTest(t)
	total := maxSyncDeltaRows + 120
	tasks := make([]Task, 0, total)
	for i := 0; i < total; i++ {
		tasks = append(tasks, Task{
			ID: "t" + strconv.Itoa(i), ListID: "l1",
			Title: "任务 " + strconv.Itoa(i), CreatedAt: 1000, UpdatedAt: 1000,
		})
	}
	if _, err := store.Sync(user.ID, &SyncRequest{Cursor: 0, BatchID: "seed", Changes: SyncChanges{
		Lists: []List{{ID: "l1", Name: "清单", CreatedAt: 1000, UpdatedAt: 1000}},
		Tasks: tasks,
	}}); err != nil {
		t.Fatalf("seed: %v", err)
	}

	seen := map[string]bool{}
	cursor := int64(0)
	pages := 0
	for {
		resp, err := store.Sync(user.ID, &SyncRequest{Cursor: cursor, BatchID: "page-" + strconv.Itoa(pages)})
		if err != nil {
			t.Fatalf("page %d: %v", pages, err)
		}
		pages++
		if got := len(resp.Lists) + len(resp.Tasks) + len(resp.Tombstones); got > maxSyncDeltaRows {
			t.Fatalf("page %d returned %d rows, cap is %d", pages, got, maxSyncDeltaRows)
		}
		for _, list := range resp.Lists {
			if seen["list:"+list.ID] {
				t.Fatalf("duplicate list %s across pages", list.ID)
			}
			seen["list:"+list.ID] = true
		}
		for _, task := range resp.Tasks {
			if seen["task:"+task.ID] {
				t.Fatalf("duplicate task %s across pages", task.ID)
			}
			seen["task:"+task.ID] = true
		}
		if resp.Cursor <= cursor {
			t.Fatalf("cursor must advance: %d -> %d", cursor, resp.Cursor)
		}
		cursor = resp.Cursor
		if !resp.HasMore {
			break
		}
		if pages > 10 {
			t.Fatalf("paging did not terminate")
		}
	}
	if len(seen) != total+1 {
		t.Fatalf("paged %d entities, want %d", len(seen), total+1)
	}
	if pages < 2 {
		t.Fatalf("expected at least 2 pages, got %d", pages)
	}
}

// 单条超大记录命中响应预算时返回明确错误。
// 新写入会被字段校验挡住（见下一个用例），这里直接落库模拟历史遗留数据。
func TestSyncResponseTooLarge(t *testing.T) {
	store, user, _ := newStoreForTest(t)
	if _, err := store.Sync(user.ID, &SyncRequest{Cursor: 0, BatchID: "seed", Changes: SyncChanges{
		Lists: []List{{ID: "l1", Name: "清单", CreatedAt: 1000, UpdatedAt: 1000}},
	}}); err != nil {
		t.Fatalf("seed: %v", err)
	}
	huge := strings.Repeat("x", maxSyncResponseBytes+1024)
	if _, err := store.db.Exec(
		`INSERT INTO tasks (user_id, id, list_id, title, completed, created_at, updated_at, seq)
		 VALUES (?, 't-huge', 'l1', ?, 0, 1000, 1000, 999)`, user.ID, huge,
	); err != nil {
		t.Fatalf("insert legacy huge task: %v", err)
	}
	_, err := store.Sync(user.ID, &SyncRequest{Cursor: 0, BatchID: "pull"})
	if err == nil {
		t.Fatalf("want ErrSyncResponseTooLarge")
	}
	if !strings.Contains(err.Error(), ErrSyncResponseTooLarge.Error()) {
		t.Fatalf("unexpected error: %v", err)
	}
	if code := errorCodeFor(http.StatusRequestEntityTooLarge, err.Error()); code != "SYNC_RESPONSE_TOO_LARGE" {
		t.Fatalf("code = %q", code)
	}
}

// 超长字段在写入阶段被拒绝（400），不会污染增量。
func TestSyncRejectsOversizedFields(t *testing.T) {
	store, user, _ := newStoreForTest(t)
	_, err := store.Sync(user.ID, &SyncRequest{Cursor: 0, BatchID: "big", Changes: SyncChanges{
		Lists: []List{{ID: "l1", Name: "清单", CreatedAt: 1000, UpdatedAt: 1000}},
		Tasks: []Task{{ID: "t1", ListID: "l1", Title: strings.Repeat("字", maxTaskTitleRunes+1),
			CreatedAt: 1000, UpdatedAt: 1000}},
	}})
	if err == nil || !strings.Contains(err.Error(), ErrFieldTooLong.Error()) {
		t.Fatalf("want ErrFieldTooLong, got %v", err)
	}
	// 事务回滚：清单也不能留下。
	stats, err := store.Stats()
	if err != nil {
		t.Fatalf("stats: %v", err)
	}
	if stats["lists"] != 0 || stats["tasks"] != 0 {
		t.Fatalf("failed batch must roll back: %+v", stats)
	}
}

// P1：幂等批次键按时间清理。
func TestSyncBatchRetention(t *testing.T) {
	store, user, _ := newStoreForTest(t)
	old := nowMillis() - int64(syncBatchRetention/time.Millisecond) - 60_000
	if _, err := store.db.Exec(
		`INSERT INTO sync_batches (user_id, batch_id, created_at) VALUES (?, ?, ?)`,
		user.ID, "stale-batch", old,
	); err != nil {
		t.Fatalf("insert stale: %v", err)
	}
	if _, err := store.Sync(user.ID, &SyncRequest{Cursor: 0, BatchID: "fresh"}); err != nil {
		t.Fatalf("sync: %v", err)
	}
	var stale, fresh int
	_ = store.db.QueryRow(`SELECT COUNT(*) FROM sync_batches WHERE batch_id = 'stale-batch'`).Scan(&stale)
	_ = store.db.QueryRow(`SELECT COUNT(*) FROM sync_batches WHERE batch_id = 'fresh'`).Scan(&fresh)
	if stale != 0 {
		t.Fatalf("stale batch row not pruned")
	}
	if fresh != 1 {
		t.Fatalf("fresh batch row must be kept, got %d", fresh)
	}
}

// P1：/api/auth/forgot 限流 + 同一账号只留一条 pending 申请。
func TestForgotPasswordRateLimitedAndDeduped(t *testing.T) {
	store, user, _ := newStoreForTest(t)
	srv := httptest.NewServer(newHandlerWith(store, t.TempDir(), nil, "http://x", corsPolicy{}))
	defer srv.Close()

	limited := 0
	for i := 0; i < 12; i++ {
		res := postJSON(t, srv.URL+"/api/auth/forgot",
			map[string]string{"email": user.Email}, nil)
		res.Body.Close()
		if res.StatusCode == http.StatusTooManyRequests {
			limited++
			if res.Header.Get("Retry-After") == "" {
				t.Fatalf("429 must carry Retry-After")
			}
		}
	}
	if limited != 2 {
		t.Fatalf("forgot limiter passed=%d limited=%d, want 2 limited (10/15min)", 12-limited, limited)
	}
	_, total, err := store.ListResetRequests("pending", 100, 0)
	if err != nil {
		t.Fatalf("list: %v", err)
	}
	if total != 1 {
		t.Fatalf("pending reset requests = %d, want 1 (dedupe)", total)
	}
}

// 鉴权读路径不再每次请求都写 last_seen_at。
func TestAuthenticateThrottlesLastSeenWrite(t *testing.T) {
	store, _, token := newStoreForTest(t)
	hash := hashToken(token)
	readLastSeen := func() int64 {
		var v int64
		if err := store.db.QueryRow(`SELECT last_seen_at FROM sessions WHERE token_hash = ?`, hash).Scan(&v); err != nil {
			t.Fatalf("read last_seen_at: %v", err)
		}
		return v
	}
	if _, err := store.Authenticate(token); err != nil {
		t.Fatalf("auth: %v", err)
	}
	first := readLastSeen()
	if _, err := store.Authenticate(token); err != nil {
		t.Fatalf("auth: %v", err)
	}
	if second := readLastSeen(); second != first {
		t.Fatalf("last_seen_at must not be rewritten within the throttle window: %d -> %d", first, second)
	}

	// 超过阈值后必须刷新。
	stale := nowMillis() - int64(lastSeenRefreshInterval/time.Millisecond) - 1000
	if _, err := store.db.Exec(`UPDATE sessions SET last_seen_at = ? WHERE token_hash = ?`, stale, hash); err != nil {
		t.Fatalf("force stale: %v", err)
	}
	if _, err := store.Authenticate(token); err != nil {
		t.Fatalf("auth: %v", err)
	}
	if got := readLastSeen(); got <= stale {
		t.Fatalf("last_seen_at should be refreshed after the interval: %d", got)
	}
}

// 列表与任务删除后再同步，不得出现孤儿任务（HTTP 层断言 lists=0 tasks=0）。
func TestListDeletionLeavesNoOrphansOverHTTP(t *testing.T) {
	srv := newTestServer(t)
	token := registerUser(t, srv.URL, "user@example.com", "password123")
	seed := SyncRequest{
		Cursor: 0, BatchID: "seed",
		Changes: SyncChanges{
			Lists: []List{{ID: "l1", Name: "清单", CreatedAt: 1000, UpdatedAt: 1000}},
			Tasks: []Task{
				{ID: "t1", ListID: "l1", Title: "a", CreatedAt: 1000, UpdatedAt: 1000},
				{ID: "t2", ListID: "l1", Title: "b", CreatedAt: 1000, UpdatedAt: 1000},
			},
		},
	}
	resp := mustSync(t, srv.URL, token, seed)
	resp = mustSync(t, srv.URL, token, SyncRequest{
		Cursor: resp.Cursor, BatchID: "del",
		Changes: SyncChanges{Tombstones: []Tombstone{{Entity: "list", ID: "l1", DeletedAt: 9000}}},
	})
	if len(resp.Lists) != 0 || len(resp.Tasks) != 0 {
		t.Fatalf("deleted list must not return rows: %+v", resp)
	}
	full := mustSync(t, srv.URL, token, SyncRequest{Cursor: 0, BatchID: "full"})
	if len(full.Lists) != 0 || len(full.Tasks) != 0 {
		t.Fatalf("lists=0 tasks=0 expected, got lists=%d tasks=%d", len(full.Lists), len(full.Tasks))
	}
}
