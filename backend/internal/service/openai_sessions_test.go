package service

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/stretchr/testify/require"
)

func TestNormalizeChatGPTSessions(t *testing.T) {
	raw := `{"show_session_manager":true,"devices":[
	 {"display_name":"Mac","human_readable_description":"Mac · macOS 10.15.7","platform":"macos","os_version":"10.15.7","device_model":"Mac",
	  "is_trusted_device":false,"is_current_device":false,"session_id":"us_ebQGjfVNSFDGqiFsGLRZlXwl","session_created_at_seconds":1795536850.1,
	  "last_signed_in_timestamp_second":1795536860,"last_signed_in_city":"Honolulu","last_signed_in_region_code":"HI","last_signed_in_country":"US",
	  "app_sessions":[{"client_name":"Codex"}]},
	 {"display_name":"iPhone","human_readable_description":"iPhone · iOS 27","platform":"ios","is_current_device":true,"session_id":"x",
	  "last_signed_in_timestamp_second":1795936125,"last_signed_in_city":"Singapore","last_signed_in_country":"SG",
	  "app_sessions":[{"client_name":"ChatGPT iOS"},{"client_name":" "}]}]}`
	var p chatGPTSessionsPayload
	if err := json.Unmarshal([]byte(raw), &p); err != nil {
		t.Fatal(err)
	}
	got := normalizeChatGPTSessions(p)
	if len(got.Devices) != 2 || got.FetchedAt == 0 {
		t.Fatalf("unexpected: %+v", got)
	}
	first, second := got.Devices[0], got.Devices[1]
	if first.DisplayName != "iPhone" || !first.Current || len(first.Clients) != 1 || first.Clients[0] != "ChatGPT iOS" || first.SessionIDTail != "x" {
		t.Fatalf("newest first / client names trimmed: %+v", first)
	}
	if second.City != "Honolulu" || second.Region != "HI" || second.Country != "US" || second.LastSignedIn != 1795536860 ||
		second.CreatedAt != 1795536850 || second.Clients[0] != "Codex" || second.SessionIDTail != "GLRZlXwl"[2:] {
		t.Fatalf("fields: %+v", second)
	}
}

func newSessionsTestService(t *testing.T, handler http.HandlerFunc) (*OpenAIQuotaService, *httptest.Server) {
	t.Helper()
	account := &Account{ID: 100, Platform: PlatformOpenAI, Type: AccountTypeOAuth, Status: StatusActive,
		Credentials: map[string]any{"chatgpt_account_id": "test-workspace"}}
	repo := &stubQuotaAccountRepo{accounts: map[int64]*Account{100: account}}
	tokens := &stubQuotaTokenCache{tokens: map[string]string{OpenAITokenCacheKey(account): "test-token"}}
	srv := httptest.NewServer(handler)
	t.Cleanup(srv.Close)
	return NewOpenAIQuotaService(repo, nil, NewOpenAITokenProvider(repo, tokens, nil), newQuotaRedirectingFactory(srv), nil), srv
}

const sessionsTestBody = `{"devices":[
 {"display_name":"Mac","session_id":"us_self","is_current_device":true,"last_signed_in_timestamp_second":20,"app_sessions":[{"client_name":"Codex"}]},
 {"display_name":"iPhone","session_id":"us_other","is_current_device":false,"last_signed_in_timestamp_second":10,"app_sessions":[{"client_name":"ChatGPT iOS"}]}]}`

func TestQueryAndRevokeChatGPTSessions(t *testing.T) {
	var revoked []string
	svc, _ := newSessionsTestService(t, func(w http.ResponseWriter, r *http.Request) {
		require.Equal(t, "Bearer test-token", r.Header.Get("Authorization"))
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/backend-api/accounts/sessions":
			require.Equal(t, http.MethodGet, r.Method)
			if len(revoked) > 0 {
				_, _ = w.Write([]byte(`{"devices":[{"display_name":"Mac","session_id":"us_self","is_current_device":true,"app_sessions":[{"client_name":"Codex"}]}]}`))
				return
			}
			_, _ = w.Write([]byte(sessionsTestBody))
		case "/backend-api/accounts/sessions/revoke":
			require.Equal(t, http.MethodPost, r.Method)
			var body map[string]string
			require.NoError(t, json.NewDecoder(r.Body).Decode(&body))
			revoked = append(revoked, body["session_id"])
			_, _ = w.Write([]byte(`{}`))
		default:
			http.NotFound(w, r)
		}
	})
	ctx := context.Background()
	got, err := svc.QuerySessions(ctx, 100)
	require.NoError(t, err)
	require.Len(t, got.Devices, 2)
	require.Equal(t, "us_self", got.Devices[0].SessionID)

	// sub2api 自己用的会话不能退出，也不会发请求
	_, err = svc.RevokeSession(ctx, 100, "us_self")
	require.Error(t, err)
	require.Empty(t, revoked)
	// 已经不在的会话
	_, err = svc.RevokeSession(ctx, 100, "us_gone")
	require.Error(t, err)
	require.Empty(t, revoked)

	after, err := svc.RevokeSession(ctx, 100, "us_other")
	require.NoError(t, err)
	require.Equal(t, []string{"us_other"}, revoked)
	require.Len(t, after.Devices, 1)
}

func TestChatGPTSessionsSummaryUsesCache(t *testing.T) {
	calls := 0
	svc, _ := newSessionsTestService(t, func(w http.ResponseWriter, r *http.Request) {
		calls++
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"devices":[
 {"session_id":"a","is_current_device":true,"last_signed_in_city":"Honolulu","last_signed_in_country":"US"},
 {"session_id":"b","last_signed_in_city":"Honolulu","last_signed_in_country":"US"},
 {"session_id":"c","last_signed_in_city":"Tokyo","last_signed_in_country":"JP"},
 {"session_id":"d"}]}`))
	})
	chatGPTSessionsCache.Lock()
	chatGPTSessionsCache.m = map[int64]*ChatGPTSessions{}
	chatGPTSessionsCache.Unlock()
	ctx := context.Background()

	got := svc.SessionsSummary(ctx, []int64{100, 999}, false)
	require.Equal(t, ChatGPTSessionsBrief{N: 4, Odd: 1, Usual: "Honolulu, US", FetchedAt: got[100].FetchedAt}, got[100])
	require.NotEmpty(t, got[999].Error) // 不存在的账号只在它自己那里报错
	require.Equal(t, 1, calls)

	svc.SessionsSummary(ctx, []int64{100}, false)
	require.Equal(t, 1, calls) // 10 分钟内用缓存
	svc.SessionsSummary(ctx, []int64{100}, true)
	require.Equal(t, 2, calls) // fresh 重新查
}
