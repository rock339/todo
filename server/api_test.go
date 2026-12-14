package main

import (
	"encoding/json"
	"net/http"
	"strings"
	"testing"
)

// 这些用例补充 store_test.go 未覆盖的 HTTP 层边界：
// 注册/登录失败分支、跨用户隔离（含 batchId 与 seq 游标）、墓碑传播、旧更新与批量写入的相互作用。

func TestRegisterAndLoginRejectBadInput(t *testing.T) {
	srv := newTestServer(t)
	base := srv.URL

	cases := []struct {
		name    string
		path    string
		payload any
		want    int
	}{
		{"register empty body", "/api/auth/register", map[string]string{}, http.StatusBadRequest},
		{"register missing password", "/api/auth/register", map[string]string{"email": "a@b.com"}, http.StatusBadRequest},
		{"register invalid email", "/api/auth/register", map[string]string{"email": "a@b", "password": "password123"}, http.StatusBadRequest},
		{"register short password", "/api/auth/register", map[string]string{"email": "a@b.com", "password": "1234567"}, http.StatusBadRequest},
		{"login unknown account", "/api/auth/login", map[string]string{"email": "nobody@example.com", "password": "password123"}, http.StatusUnauthorized},
		{"login invalid email", "/api/auth/login", map[string]string{"email": "bad", "password": "password123"}, http.StatusUnauthorized},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			status, raw := doJSON(t, http.MethodPost, base+tc.path, tc.payload, "")
			if status != tc.want {
				t.Fatalf("status = %d, want %d, body=%s", status, tc.want, raw)
			}
			var body map[string]string
			if err := json.Unmarshal(raw, &body); err != nil {
				t.Fatalf("decode error body: %v (%s)", err, raw)
			}
			if body["error"] == "" {
				t.Fatalf("error body missing message: %s", raw)
			}
		})
	}

	// 非法 JSON 与错误方法。
	req, err := http.NewRequest(http.MethodPost, base+"/api/auth/login", strings.NewReader("{not json"))
	if err != nil {
		t.Fatalf("new request: %v", err)
	}
	req.Header.Set("Content-Type", "application/json")
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatalf("login invalid json: %v", err)
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusBadRequest {
		t.Fatalf("invalid json status = %d, want 400", res.StatusCode)
	}

	if status, _ := doJSON(t, http.MethodGet, base+"/api/auth/login", nil, ""); status != http.StatusMethodNotAllowed {
		t.Fatalf("GET login status = %d, want 405", status)
	}
	if status, _ := doJSON(t, http.MethodGet, base+"/api/sync", nil, ""); status != http.StatusMethodNotAllowed {
		t.Fatalf("GET sync status = %d, want 405", status)
	}
}

func TestSyncRequiresJSONAndValidBatch(t *testing.T) {
	srv := newTestServer(t)
	token := registerUser(t, srv.URL, "user@example.com", "password123")

	req, err := http.NewRequest(http.MethodPost, srv.URL+"/api/sync", strings.NewReader("{"))
	if err != nil {
		t.Fatalf("new request: %v", err)
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", "Bearer "+token)
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatalf("sync invalid json: %v", err)
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusBadRequest {
		t.Fatalf("invalid json status = %d, want 400", res.StatusCode)
	}

	// batchId 上限 128 字符：恰好 128 可用，129 拒绝。
	ok := SyncRequest{Cursor: 0, BatchID: strings.Repeat("b", maxBatchIDLen)}
	if status, _ := doSync(t, srv.URL, token, ok); status != http.StatusOK {
		t.Fatalf("128-char batchId status = %d, want 200", status)
	}
	tooLong := SyncRequest{Cursor: 0, BatchID: strings.Repeat("b", maxBatchIDLen+1)}
	if status, _ := doSync(t, srv.URL, token, tooLong); status != http.StatusBadRequest {
		t.Fatalf("129-char batchId status = %d, want 400", status)
	}
}

func TestCrossUserIsolation(t *testing.T) {
	srv := newTestServer(t)
	base := srv.URL

	tokenA := registerUser(t, base, "alice@example.com", "password123")
	tokenB := registerUser(t, base, "bob@example.com", "password123")

	// A 写入与被删除的数据，B 完全看不到。
	mustSync(t, base, tokenA, SyncRequest{
		Cursor:  0,
		BatchID: "a-seed",
		Changes: SyncChanges{
			Lists: []List{{ID: "shared-id", Name: "A 的清单", Color: "#111", CreatedAt: t0, UpdatedAt: t0}},
			Tasks: []Task{{ID: "shared-task", ListID: "shared-id", Title: "A 的任务", CreatedAt: t0, UpdatedAt: t0}},
		},
	})

	bSnapshot := mustSync(t, base, tokenB, SyncRequest{Cursor: 0, BatchID: "b-check"})
	if len(bSnapshot.Lists) != 0 || len(bSnapshot.Tasks) != 0 || len(bSnapshot.Tombstones) != 0 {
		t.Fatalf("B 不应看到 A 的数据: %+v", bSnapshot)
	}

	// B 可以用相同 ID 创建自己的记录，互不覆盖。
	mustSync(t, base, tokenB, SyncRequest{
		Cursor:  0,
		BatchID: "b-seed",
		Changes: SyncChanges{
			Lists: []List{{ID: "shared-id", Name: "B 的清单", Color: "#222", CreatedAt: t0, UpdatedAt: t0 + 100}},
			Tasks: []Task{{ID: "shared-task", ListID: "shared-id", Title: "B 的任务", CreatedAt: t0, UpdatedAt: t0 + 100}},
		},
	})

	aSnapshot := mustSync(t, base, tokenA, SyncRequest{Cursor: 0, BatchID: "a-check"})
	if len(aSnapshot.Lists) != 1 || aSnapshot.Lists[0].Name != "A 的清单" {
		t.Fatalf("A 的数据被 B 覆盖: %+v", aSnapshot.Lists)
	}
	if len(aSnapshot.Tasks) != 1 || aSnapshot.Tasks[0].Title != "A 的任务" {
		t.Fatalf("A 的任务被 B 覆盖: %+v", aSnapshot.Tasks)
	}
	bLatest := mustSync(t, base, tokenB, SyncRequest{Cursor: 0, BatchID: "b-check-2"})
	if len(bLatest.Lists) != 1 || bLatest.Lists[0].Name != "B 的清单" {
		t.Fatalf("B 的数据不正确: %+v", bLatest.Lists)
	}

	// A 删除自己的清单不影响 B。
	mustSync(t, base, tokenA, SyncRequest{
		Cursor:  aSnapshot.Cursor,
		BatchID: "a-delete",
		Changes: SyncChanges{
			Tombstones: []Tombstone{{Entity: "list", ID: "shared-id", DeletedAt: t0 + 500}},
		},
	})
	bAfterDelete := mustSync(t, base, tokenB, SyncRequest{Cursor: 0, BatchID: "b-after-delete"})
	if len(bAfterDelete.Lists) != 1 || bAfterDelete.Lists[0].Name != "B 的清单" {
		t.Fatalf("A 的删除影响了 B: %+v", bAfterDelete)
	}
	if len(bAfterDelete.Tombstones) != 0 {
		t.Fatalf("B 不应收到 A 的墓碑: %+v", bAfterDelete.Tombstones)
	}
}

func TestBatchIDIsScopedPerUser(t *testing.T) {
	srv := newTestServer(t)
	base := srv.URL

	tokenA := registerUser(t, base, "alice@example.com", "password123")
	tokenB := registerUser(t, base, "bob@example.com", "password123")

	mustSync(t, base, tokenA, SyncRequest{
		Cursor:  0,
		BatchID: "shared-batch",
		Changes: SyncChanges{
			Lists: []List{{ID: "l-a", Name: "A", Color: "#111", CreatedAt: t0, UpdatedAt: t0}},
		},
	})

	// 同一个 batchId 在 B 名下必须照常生效（幂等键按 user_id 隔离）。
	resp := mustSync(t, base, tokenB, SyncRequest{
		Cursor:  0,
		BatchID: "shared-batch",
		Changes: SyncChanges{
			Lists: []List{{ID: "l-b", Name: "B", Color: "#222", CreatedAt: t0, UpdatedAt: t0}},
		},
	})
	if resp.Cursor != 1 || len(resp.Lists) != 1 || resp.Lists[0].ID != "l-b" {
		t.Fatalf("B 的写入被 A 的 batchId 去重: %+v", resp)
	}
}

func TestCursorIsPerUserAndMonotonic(t *testing.T) {
	srv := newTestServer(t)
	base := srv.URL

	tokenA := registerUser(t, base, "alice@example.com", "password123")
	tokenB := registerUser(t, base, "bob@example.com", "password123")

	resp := mustSync(t, base, tokenA, SyncRequest{
		Cursor:  0,
		BatchID: "a1",
		Changes: SyncChanges{
			Lists: []List{
				{ID: "l1", Name: "L1", Color: "#111", CreatedAt: t0, UpdatedAt: t0},
				{ID: "l2", Name: "L2", Color: "#222", CreatedAt: t0, UpdatedAt: t0},
			},
		},
	})
	if resp.Cursor != 2 {
		t.Fatalf("A cursor = %d, want 2", resp.Cursor)
	}

	bResp := mustSync(t, base, tokenB, SyncRequest{Cursor: 0, BatchID: "b1"})
	if bResp.Cursor != 0 {
		t.Fatalf("B cursor = %d, want 0（游标必须按用户独立）", bResp.Cursor)
	}

	// 用旧游标重复拉取只会拿到已经存在的记录，不会重复推进游标。
	again := mustSync(t, base, tokenA, SyncRequest{Cursor: 0, BatchID: "a2"})
	if again.Cursor != 2 || len(again.Lists) != 2 {
		t.Fatalf("A 重放拉取异常: %+v", again)
	}
	if delta := mustSync(t, base, tokenA, SyncRequest{Cursor: again.Cursor, BatchID: "a3"}); len(delta.Lists) != 0 {
		t.Fatalf("A 增量应为空: %+v", delta.Lists)
	}
}

func TestTombstonePropagatesToOtherDevice(t *testing.T) {
	srv := newTestServer(t)
	base := srv.URL

	// 同一账号的两台设备：A 推送后，B 用 cursor=0 全量拉取。
	token := registerUser(t, base, "user@example.com", "password123")

	mustSync(t, base, token, SyncRequest{
		Cursor:  0,
		BatchID: "device-a-seed",
		Changes: SyncChanges{
			Lists: []List{{ID: "l1", Name: "工作", Color: "#111", CreatedAt: t0, UpdatedAt: t0}},
			Tasks: []Task{
				{ID: "t1", ListID: "l1", Title: "任务一", CreatedAt: t0, UpdatedAt: t0},
				{ID: "t2", ListID: "l1", Title: "任务二", CreatedAt: t0, UpdatedAt: t0},
			},
		},
	})

	// 设备 B 拉取到 1 个清单 + 2 个任务。
	deviceB := mustSync(t, base, token, SyncRequest{Cursor: 0, BatchID: "device-b-pull"})
	if len(deviceB.Lists) != 1 || len(deviceB.Tasks) != 2 {
		t.Fatalf("设备 B 初次拉取不完整: %+v", deviceB)
	}

	// 设备 A 删除任务 t1，并删除清单 l1（同时为两个任务补墓碑）。
	mustSync(t, base, token, SyncRequest{
		Cursor:  deviceB.Cursor,
		BatchID: "device-a-delete",
		Changes: SyncChanges{
			Tombstones: []Tombstone{
				{Entity: "task", ID: "t1", DeletedAt: t0 + 100},
				{Entity: "task", ID: "t2", DeletedAt: t0 + 100},
				{Entity: "list", ID: "l1", DeletedAt: t0 + 100},
			},
		},
	})

	// 设备 B 只拉增量：三条墓碑都要出现，且不再返回被删记录。
	incremental := mustSync(t, base, token, SyncRequest{Cursor: deviceB.Cursor, BatchID: "device-b-delta"})
	if len(incremental.Lists) != 0 || len(incremental.Tasks) != 0 {
		t.Fatalf("删除后不应返回记录: %+v", incremental)
	}
	seen := map[string]bool{}
	for _, tomb := range incremental.Tombstones {
		seen[tomb.Entity+":"+tomb.ID] = true
	}
	for _, key := range []string{"task:t1", "task:t2", "list:l1"} {
		if !seen[key] {
			t.Fatalf("增量缺少墓碑 %s: %+v", key, incremental.Tombstones)
		}
	}

	// 新设备全量拉取也只会看到墓碑。
	fresh := mustSync(t, base, token, SyncRequest{Cursor: 0, BatchID: "device-c-full"})
	if len(fresh.Lists) != 0 || len(fresh.Tasks) != 0 || len(fresh.Tombstones) != 3 {
		t.Fatalf("新设备全量拉取异常: %+v", fresh)
	}
}

func TestStaleTaskUpdateIsIgnoredAfterNewerWrite(t *testing.T) {
	srv := newTestServer(t)
	base := srv.URL
	token := registerUser(t, base, "user@example.com", "password123")

	mustSync(t, base, token, SyncRequest{
		Cursor:  0,
		BatchID: "seed",
		Changes: SyncChanges{
			Lists: []List{{ID: "l1", Name: "清单", Color: "#111", CreatedAt: t0, UpdatedAt: t0}},
			Tasks: []Task{{ID: "t1", ListID: "l1", Title: "新标题", CreatedAt: t0, UpdatedAt: t0 + 500}},
		},
	})

	// 旧编辑（更小的时间戳）不能覆盖新标题。
	resp := mustSync(t, base, token, SyncRequest{
		Cursor:  2,
		BatchID: "stale",
		Changes: SyncChanges{
			Tasks: []Task{{ID: "t1", ListID: "l1", Title: "旧标题", CreatedAt: t0, UpdatedAt: t0 + 100}},
		},
	})
	if resp.Cursor != 2 || len(resp.Tasks) != 0 {
		t.Fatalf("旧更新应被忽略: %+v", resp)
	}

	latest := mustSync(t, base, token, SyncRequest{Cursor: 0, BatchID: "verify"})
	if len(latest.Tasks) != 1 || latest.Tasks[0].Title != "新标题" {
		t.Fatalf("标题被旧更新覆盖: %+v", latest.Tasks)
	}

	// 同一批次内的重复记录按顺序应用，后者时间戳更新时胜出。
	resp = mustSync(t, base, token, SyncRequest{
		Cursor:  2,
		BatchID: "same-batch",
		Changes: SyncChanges{
			Tasks: []Task{
				{ID: "t1", ListID: "l1", Title: "批次内旧值", CreatedAt: t0, UpdatedAt: t0 + 600},
				{ID: "t1", ListID: "l1", Title: "批次内新值", CreatedAt: t0, UpdatedAt: t0 + 700},
			},
		},
	})
	if resp.Cursor != 4 || len(resp.Tasks) != 1 || resp.Tasks[0].Title != "批次内新值" {
		t.Fatalf("同批次写入结果异常: %+v", resp)
	}
}
