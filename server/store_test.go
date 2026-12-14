package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
)

const t0 int64 = 1700000000000

func decodeAPIError(t *testing.T, raw []byte) apiError {
	t.Helper()
	var body apiError
	if err := json.Unmarshal(raw, &body); err != nil {
		t.Fatalf("decode error body: %v (%s)", err, raw)
	}
	return body
}

func newTestServer(t *testing.T) *httptest.Server {
	t.Helper()
	store, err := Open(filepath.Join(t.TempDir(), "todo.db"))
	if err != nil {
		t.Fatalf("open store: %v", err)
	}
	srv := httptest.NewServer(newHandler(store, t.TempDir()))
	t.Cleanup(func() {
		srv.Close()
		store.Close()
	})
	return srv
}

func doJSON(t *testing.T, method, url string, payload any, token string) (int, []byte) {
	t.Helper()
	var body io.Reader
	if payload != nil {
		buf := &bytes.Buffer{}
		if err := json.NewEncoder(buf).Encode(payload); err != nil {
			t.Fatalf("encode request: %v", err)
		}
		body = buf
	}
	req, err := http.NewRequest(method, url, body)
	if err != nil {
		t.Fatalf("new request: %v", err)
	}
	if payload != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatalf("%s %s: %v", method, url, err)
	}
	defer res.Body.Close()
	raw, err := io.ReadAll(res.Body)
	if err != nil {
		t.Fatalf("read response: %v", err)
	}
	return res.StatusCode, raw
}

// ensureAdmin initializes the instance when it has no accounts.
// 0.2.0 起初始化之前禁止自助注册，因此使用 registerUser 的测试需要先有一个管理员。
func ensureAdmin(t *testing.T, base string) {
	t.Helper()
	status, raw := doJSON(t, http.MethodGet, base+"/api/setup/status", nil, "")
	if status != http.StatusOK {
		t.Fatalf("setup status = %d body=%s", status, raw)
	}
	var state struct {
		NeedsSetup bool `json:"needsSetup"`
	}
	if err := json.Unmarshal(raw, &state); err != nil {
		t.Fatalf("decode setup status: %v", err)
	}
	if !state.NeedsSetup {
		return
	}
	status, raw = doJSON(t, http.MethodPost, base+"/api/setup/init",
		map[string]string{"email": "root@example.com", "password": "password123"}, "")
	if status != http.StatusCreated && status != http.StatusConflict {
		t.Fatalf("bootstrap admin status = %d body=%s", status, raw)
	}
}

func registerUser(t *testing.T, base, email, password string) string {
	t.Helper()
	ensureAdmin(t, base)
	status, raw := doJSON(t, http.MethodPost, base+"/api/auth/register",
		map[string]string{"email": email, "password": password}, "")
	if status != http.StatusOK {
		t.Fatalf("register status = %d body=%s", status, raw)
	}
	var out struct {
		Token string `json:"token"`
		Email string `json:"email"`
	}
	if err := json.Unmarshal(raw, &out); err != nil {
		t.Fatalf("decode register: %v", err)
	}
	if out.Token == "" {
		t.Fatalf("empty token in %s", raw)
	}
	return out.Token
}

func doSync(t *testing.T, base, token string, req SyncRequest) (int, SyncResponse) {
	t.Helper()
	status, raw := doJSON(t, http.MethodPost, base+"/api/sync", req, token)
	var resp SyncResponse
	if status == http.StatusOK {
		if err := json.Unmarshal(raw, &resp); err != nil {
			t.Fatalf("decode sync: %v body=%s", err, raw)
		}
	}
	return status, resp
}

func mustSync(t *testing.T, base, token string, req SyncRequest) SyncResponse {
	t.Helper()
	status, resp := doSync(t, base, token, req)
	if status != http.StatusOK {
		t.Fatalf("sync status = %d", status)
	}
	return resp
}

func TestAuthFlowAndUnauthorized(t *testing.T) {
	t.Setenv("CORS_ALLOWED_ORIGINS", "http://localhost:5173")
	srv := newTestServer(t)
	base := srv.URL
	ensureAdmin(t, base)

	status, raw := doJSON(t, http.MethodPost, base+"/api/auth/register",
		map[string]string{"email": "  Alice@Example.COM ", "password": "password123"}, "")
	if status != http.StatusOK {
		t.Fatalf("register status = %d body=%s", status, raw)
	}
	var reg struct {
		Token string `json:"token"`
		Email string `json:"email"`
	}
	if err := json.Unmarshal(raw, &reg); err != nil {
		t.Fatalf("decode register: %v", err)
	}
	if reg.Email != "alice@example.com" {
		t.Fatalf("email not normalized: %q", reg.Email)
	}
	if len(reg.Token) != 64 {
		t.Fatalf("token should be 32 random bytes hex, got %d chars", len(reg.Token))
	}

	// Duplicate registration.
	if status, _ := doJSON(t, http.MethodPost, base+"/api/auth/register",
		map[string]string{"email": "alice@example.com", "password": "password123"}, ""); status != http.StatusConflict {
		t.Fatalf("duplicate register status = %d, want 409", status)
	}
	// Invalid email and weak password.
	if status, _ := doJSON(t, http.MethodPost, base+"/api/auth/register",
		map[string]string{"email": "not-an-email", "password": "password123"}, ""); status != http.StatusBadRequest {
		t.Fatalf("invalid email status = %d, want 400", status)
	}
	if status, _ := doJSON(t, http.MethodPost, base+"/api/auth/register",
		map[string]string{"email": "bob@example.com", "password": "short"}, ""); status != http.StatusBadRequest {
		t.Fatalf("weak password status = %d, want 400", status)
	}

	// Wrong password.
	status, raw = doJSON(t, http.MethodPost, base+"/api/auth/login",
		map[string]string{"email": "alice@example.com", "password": "wrong-password"}, "")
	if status != http.StatusUnauthorized {
		t.Fatalf("wrong password status = %d, want 401", status)
	}
	if got := decodeAPIError(t, raw); got.Error != "unauthorized" || got.Code != "UNAUTHORIZED" {
		t.Fatalf("401 body = %s", raw)
	}

	// Successful login issues a new token.
	status, raw = doJSON(t, http.MethodPost, base+"/api/auth/login",
		map[string]string{"email": "ALICE@example.com", "password": "password123"}, "")
	if status != http.StatusOK {
		t.Fatalf("login status = %d body=%s", status, raw)
	}
	var login struct {
		Token string `json:"token"`
		Email string `json:"email"`
	}
	if err := json.Unmarshal(raw, &login); err != nil {
		t.Fatalf("decode login: %v", err)
	}
	if login.Token == "" || login.Token == reg.Token {
		t.Fatalf("login should issue a fresh token, got %q", login.Token)
	}

	// Missing / bogus bearer token.
	for _, token := range []string{"", "deadbeef"} {
		status, raw := doJSON(t, http.MethodPost, base+"/api/sync",
			SyncRequest{Cursor: 0, BatchID: "b1"}, token)
		if status != http.StatusUnauthorized {
			t.Fatalf("sync with token %q status = %d, want 401", token, status)
		}
		if got := decodeAPIError(t, raw); got.Error != "unauthorized" || got.Code != "UNAUTHORIZED" {
			t.Fatalf("401 body = %s", raw)
		}
	}

	status, raw = doJSON(t, http.MethodGet, base+"/api/health", nil, "")
	if status != http.StatusOK || strings.TrimSpace(string(raw)) != `{"ok":true}` {
		t.Fatalf("health = %d %s", status, raw)
	}

	// CORS preflight.
	req, err := http.NewRequest(http.MethodOptions, base+"/api/sync", nil)
	if err != nil {
		t.Fatalf("new preflight request: %v", err)
	}
	req.Header.Set("Origin", "http://localhost:5173")
	req.Header.Set("Access-Control-Request-Method", "POST")
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatalf("preflight: %v", err)
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusNoContent {
		t.Fatalf("preflight status = %d, want 204", res.StatusCode)
	}
	if got := res.Header.Get("Access-Control-Allow-Origin"); got != "http://localhost:5173" {
		t.Fatalf("preflight allow-origin = %q", got)
	}
	if !strings.Contains(res.Header.Get("Access-Control-Allow-Headers"), "Authorization") {
		t.Fatalf("preflight allow-headers = %q", res.Header.Get("Access-Control-Allow-Headers"))
	}
}

func TestSyncPushPullAndIncremental(t *testing.T) {
	srv := newTestServer(t)
	token := registerUser(t, srv.URL, "user@example.com", "password123")

	resp := mustSync(t, srv.URL, token, SyncRequest{
		Cursor:  0,
		BatchID: "b1",
		Changes: SyncChanges{
			Lists: []List{{ID: "l1", Name: "Inbox", Color: "#2564cf", CreatedAt: t0, UpdatedAt: t0}},
			Tasks: []Task{{
				ID: "t1", ListID: "l1", Title: "Write tests", CreatedAt: t0, UpdatedAt: t0,
				Recurrence: json.RawMessage(`{"type":"daily"}`),
			}},
		},
	})
	if resp.Cursor != 2 {
		t.Fatalf("cursor = %d, want 2 (one seq per written row)", resp.Cursor)
	}
	if len(resp.Lists) != 1 || resp.Lists[0].Name != "Inbox" || resp.Lists[0].UpdatedAt != t0 {
		t.Fatalf("unexpected lists: %+v", resp.Lists)
	}
	if len(resp.Tasks) != 1 || resp.Tasks[0].ListID != "l1" || resp.Tasks[0].Completed {
		t.Fatalf("unexpected tasks: %+v", resp.Tasks)
	}
	if string(resp.Tasks[0].Recurrence) != `{"type":"daily"}` {
		t.Fatalf("recurrence = %s", resp.Tasks[0].Recurrence)
	}
	if len(resp.Tombstones) != 0 {
		t.Fatalf("unexpected tombstones: %+v", resp.Tombstones)
	}

	// Nothing new: empty delta, same cursor.
	resp = mustSync(t, srv.URL, token, SyncRequest{Cursor: resp.Cursor, BatchID: "b2"})
	if resp.Cursor != 2 || len(resp.Lists) != 0 || len(resp.Tasks) != 0 || len(resp.Tombstones) != 0 {
		t.Fatalf("expected empty delta, got %+v", resp)
	}

	// Update the list only: delta contains just that list.
	resp = mustSync(t, srv.URL, token, SyncRequest{
		Cursor:  2,
		BatchID: "b3",
		Changes: SyncChanges{
			Lists: []List{{ID: "l1", Name: "Renamed", Color: "#2564cf", CreatedAt: t0, UpdatedAt: t0 + 10}},
		},
	})
	if resp.Cursor != 3 || len(resp.Lists) != 1 || resp.Lists[0].Name != "Renamed" {
		t.Fatalf("unexpected update delta: %+v", resp)
	}
	if len(resp.Tasks) != 0 {
		t.Fatalf("task should not be part of the delta: %+v", resp.Tasks)
	}

	// A brand new list shows up only for a cursor that predates it.
	resp = mustSync(t, srv.URL, token, SyncRequest{
		Cursor:  resp.Cursor,
		BatchID: "b4",
		Changes: SyncChanges{
			Lists: []List{{ID: "l2", Name: "Work", Color: "#0f7b8a", CreatedAt: t0 + 20, UpdatedAt: t0 + 20}},
		},
	})
	if resp.Cursor != 4 || len(resp.Lists) != 1 || resp.Lists[0].ID != "l2" {
		t.Fatalf("unexpected new-list delta: %+v", resp)
	}

	// Full replay from cursor 0 returns both lists and the task.
	resp = mustSync(t, srv.URL, token, SyncRequest{Cursor: 0, BatchID: "b5"})
	if len(resp.Lists) != 2 || len(resp.Tasks) != 1 || resp.Cursor != 4 {
		t.Fatalf("full snapshot mismatch: %+v", resp)
	}

	// Sorting is by seq: l1 (3) then l2 (4).
	if resp.Lists[0].ID != "l1" || resp.Lists[1].ID != "l2" {
		t.Fatalf("lists not ordered by seq: %+v", resp.Lists)
	}
}

func TestTombstoneDeletesAndResurrects(t *testing.T) {
	srv := newTestServer(t)
	token := registerUser(t, srv.URL, "user@example.com", "password123")

	mustSync(t, srv.URL, token, SyncRequest{
		Cursor:  0,
		BatchID: "seed",
		Changes: SyncChanges{
			Lists: []List{{ID: "l1", Name: "Inbox", Color: "#fff", CreatedAt: t0, UpdatedAt: t0}},
			Tasks: []Task{{ID: "t1", ListID: "l1", Title: "Task", CreatedAt: t0, UpdatedAt: t0}},
		},
	})

	resp := mustSync(t, srv.URL, token, SyncRequest{
		Cursor:  2,
		BatchID: "del1",
		Changes: SyncChanges{
			Tombstones: []Tombstone{{Entity: "task", ID: "t1", DeletedAt: t0 + 100}},
		},
	})
	if resp.Cursor != 3 {
		t.Fatalf("cursor = %d, want 3", resp.Cursor)
	}
	if len(resp.Tasks) != 0 {
		t.Fatalf("deleted task must not be returned: %+v", resp.Tasks)
	}
	if len(resp.Tombstones) != 1 || resp.Tombstones[0].ID != "t1" || resp.Tombstones[0].Entity != "task" {
		t.Fatalf("tombstone missing from delta: %+v", resp.Tombstones)
	}
	if resp.Tombstones[0].DeletedAt != t0+100 {
		t.Fatalf("tombstone deletedAt = %d", resp.Tombstones[0].DeletedAt)
	}

	// Repeating the same tombstone in a new batch changes nothing.
	resp = mustSync(t, srv.URL, token, SyncRequest{
		Cursor:  3,
		BatchID: "del2",
		Changes: SyncChanges{
			Tombstones: []Tombstone{{Entity: "task", ID: "t1", DeletedAt: t0 + 100}},
		},
	})
	if resp.Cursor != 3 || len(resp.Tombstones) != 0 {
		t.Fatalf("stale tombstone should be ignored: %+v", resp)
	}

	// A stale task update cannot bring the row back.
	resp = mustSync(t, srv.URL, token, SyncRequest{
		Cursor:  3,
		BatchID: "stale",
		Changes: SyncChanges{
			Tasks: []Task{{ID: "t1", ListID: "l1", Title: "Stale", CreatedAt: t0, UpdatedAt: t0 + 50}},
		},
	})
	if resp.Cursor != 3 || len(resp.Tasks) != 0 {
		t.Fatalf("stale update must not resurrect: %+v", resp)
	}

	// A newer update resurrects the task and drops the tombstone.
	resp = mustSync(t, srv.URL, token, SyncRequest{
		Cursor:  3,
		BatchID: "revive",
		Changes: SyncChanges{
			Tasks: []Task{{ID: "t1", ListID: "l1", Title: "Back", CreatedAt: t0, UpdatedAt: t0 + 200}},
		},
	})
	if resp.Cursor != 4 || len(resp.Tasks) != 1 || resp.Tasks[0].Title != "Back" {
		t.Fatalf("expected resurrection delta, got %+v", resp)
	}

	// The tombstone is gone for freshly syncing clients.
	resp = mustSync(t, srv.URL, token, SyncRequest{Cursor: 0, BatchID: "full"})
	if len(resp.Tombstones) != 0 {
		t.Fatalf("tombstone should be removed after resurrection: %+v", resp.Tombstones)
	}
	if len(resp.Tasks) != 1 {
		t.Fatalf("task should exist after resurrection: %+v", resp.Tasks)
	}

	// An older tombstone cannot delete the now-newer task.
	resp = mustSync(t, srv.URL, token, SyncRequest{
		Cursor:  4,
		BatchID: "old-delete",
		Changes: SyncChanges{
			Tombstones: []Tombstone{{Entity: "task", ID: "t1", DeletedAt: t0 + 150}},
		},
	})
	if resp.Cursor != 4 || len(resp.Tombstones) != 0 {
		t.Fatalf("older tombstone must be ignored: %+v", resp)
	}
	if len(mustSync(t, srv.URL, token, SyncRequest{Cursor: 0, BatchID: "check"}).Tasks) != 1 {
		t.Fatalf("newer task should still exist")
	}

	// 删除清单会级联删除其下任务，并为每个任务补一条任务墓碑（同事务）。
	resp = mustSync(t, srv.URL, token, SyncRequest{
		Cursor:  4,
		BatchID: "del-list",
		Changes: SyncChanges{
			Tombstones: []Tombstone{{Entity: "list", ID: "l1", DeletedAt: t0 + 300}},
		},
	})
	if resp.Cursor != 6 || len(resp.Lists) != 0 || len(resp.Tasks) != 0 {
		t.Fatalf("list deletion mismatch: %+v", resp)
	}
	if len(resp.Tombstones) != 2 {
		t.Fatalf("want list+task tombstones, got %+v", resp.Tombstones)
	}
	entities := map[string]string{}
	for _, tomb := range resp.Tombstones {
		entities[tomb.Entity] = tomb.ID
	}
	if entities["list"] != "l1" || entities["task"] != "t1" {
		t.Fatalf("cascade tombstones mismatch: %+v", resp.Tombstones)
	}
}

func TestLWWIgnoresOlderOrEqualRecords(t *testing.T) {
	srv := newTestServer(t)
	token := registerUser(t, srv.URL, "user@example.com", "password123")

	mustSync(t, srv.URL, token, SyncRequest{
		Cursor:  0,
		BatchID: "seed",
		Changes: SyncChanges{
			Lists: []List{{ID: "l1", Name: "Inbox", Color: "#fff", CreatedAt: t0, UpdatedAt: t0 + 1000}},
		},
	})

	for _, updatedAt := range []int64{t0 + 500, t0 + 1000} {
		resp := mustSync(t, srv.URL, token, SyncRequest{
			Cursor:  1,
			BatchID: fmt.Sprintf("stale-%d", updatedAt),
			Changes: SyncChanges{
				Lists: []List{{ID: "l1", Name: "Overwritten", Color: "#000", CreatedAt: t0, UpdatedAt: updatedAt}},
			},
		})
		if resp.Cursor != 1 || len(resp.Lists) != 0 {
			t.Fatalf("updatedAt=%d should be ignored, got %+v", updatedAt, resp)
		}
	}

	resp := mustSync(t, srv.URL, token, SyncRequest{Cursor: 0, BatchID: "verify"})
	if len(resp.Lists) != 1 || resp.Lists[0].Name != "Inbox" || resp.Lists[0].Color != "#fff" {
		t.Fatalf("record was modified by a stale write: %+v", resp.Lists)
	}

	// A strictly newer write wins.
	resp = mustSync(t, srv.URL, token, SyncRequest{
		Cursor:  1,
		BatchID: "fresh",
		Changes: SyncChanges{
			Lists: []List{{ID: "l1", Name: "Fresh", Color: "#000", CreatedAt: t0, UpdatedAt: t0 + 2000}},
		},
	})
	if resp.Cursor != 2 || len(resp.Lists) != 1 || resp.Lists[0].Name != "Fresh" {
		t.Fatalf("newer write should win: %+v", resp)
	}
}

func TestSyncBatchIsIdempotent(t *testing.T) {
	srv := newTestServer(t)
	token := registerUser(t, srv.URL, "user@example.com", "password123")

	resp := mustSync(t, srv.URL, token, SyncRequest{
		Cursor:  0,
		BatchID: "batch-1",
		Changes: SyncChanges{
			Lists: []List{{ID: "l1", Name: "Inbox", Color: "#fff", CreatedAt: t0, UpdatedAt: t0}},
		},
	})
	if resp.Cursor != 1 {
		t.Fatalf("cursor = %d, want 1", resp.Cursor)
	}

	// Same batchId, different payload: changes are skipped entirely.
	resp = mustSync(t, srv.URL, token, SyncRequest{
		Cursor:  0,
		BatchID: "batch-1",
		Changes: SyncChanges{
			Lists: []List{{ID: "l2", Name: "Should not exist", Color: "#000", CreatedAt: t0, UpdatedAt: t0}},
		},
	})
	if resp.Cursor != 1 {
		t.Fatalf("cursor grew on replay: %d", resp.Cursor)
	}
	if len(resp.Lists) != 1 || resp.Lists[0].ID != "l1" {
		t.Fatalf("replay applied changes: %+v", resp.Lists)
	}

	// A different batch still works and shows the replay did not create l2.
	resp = mustSync(t, srv.URL, token, SyncRequest{Cursor: 0, BatchID: "batch-2"})
	if len(resp.Lists) != 1 || resp.Lists[0].ID != "l1" {
		t.Fatalf("unexpected state after replay: %+v", resp.Lists)
	}
	if resp.Cursor != 1 {
		t.Fatalf("cursor = %d, want 1", resp.Cursor)
	}
}

func TestOrphanTaskIsSkipped(t *testing.T) {
	srv := newTestServer(t)
	token := registerUser(t, srv.URL, "user@example.com", "password123")

	resp := mustSync(t, srv.URL, token, SyncRequest{
		Cursor:  0,
		BatchID: "orphan",
		Changes: SyncChanges{
			Tasks: []Task{{ID: "t1", ListID: "missing", Title: "Orphan", CreatedAt: t0, UpdatedAt: t0}},
		},
	})
	if resp.Cursor != 0 || len(resp.Tasks) != 0 {
		t.Fatalf("orphan task should be skipped: %+v", resp)
	}

	// Once the list exists in a later batch the task is accepted.
	mustSync(t, srv.URL, token, SyncRequest{
		Cursor:  0,
		BatchID: "create-list",
		Changes: SyncChanges{
			Lists: []List{{ID: "missing", Name: "Now here", Color: "#fff", CreatedAt: t0, UpdatedAt: t0}},
		},
	})
	resp = mustSync(t, srv.URL, token, SyncRequest{
		Cursor:  1,
		BatchID: "retry-task",
		Changes: SyncChanges{
			Tasks: []Task{{ID: "t1", ListID: "missing", Title: "Orphan", CreatedAt: t0, UpdatedAt: t0}},
		},
	})
	if resp.Cursor != 2 || len(resp.Tasks) != 1 || resp.Tasks[0].ID != "t1" {
		t.Fatalf("task should be accepted once the list exists: %+v", resp)
	}
}

func TestSyncRejectsInvalidCursorAndBatchID(t *testing.T) {
	srv := newTestServer(t)
	token := registerUser(t, srv.URL, "user@example.com", "password123")

	cases := []struct {
		name string
		req  SyncRequest
	}{
		{"negative cursor", SyncRequest{Cursor: -1, BatchID: "b1"}},
		{"empty batch", SyncRequest{Cursor: 0, BatchID: ""}},
		{"blank batch", SyncRequest{Cursor: 0, BatchID: "   "}},
		{"long batch", SyncRequest{Cursor: 0, BatchID: strings.Repeat("b", maxBatchIDLen+1)}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if status, _ := doSync(t, srv.URL, token, tc.req); status != http.StatusBadRequest {
				t.Fatalf("status = %d, want 400", status)
			}
		})
	}
}
