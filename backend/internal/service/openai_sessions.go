package service

import (
	"context"
	"log/slog"
	"net/http"
	"sort"
	"strings"
	"sync"
	"time"

	infraerrors "github.com/Wei-Shaw/sub2api/internal/pkg/errors"
)

// chatGPTSessionsURL 是 ChatGPT 设置 → 安全与登录 → 活动会话 页面读取的接口：
// 列出这个账号当前登录着的设备（设备、系统、最后登录时间、城市、是网页还是 Codex）。
// 退出某个设备用 sessions/revoke（和 ChatGPT 页面上的「Log out」一样）。
// is_current_device 是 sub2api 自己这个令牌所在的会话：退出它这个账号在 sub2api 里就失效了，所以不允许。
var (
	chatGPTSessionsURL       = "https://chatgpt.com/backend-api/accounts/sessions"
	chatGPTSessionsRevokeURL = "https://chatgpt.com/backend-api/accounts/sessions/revoke"
)

// ChatGPTSessionDevice 是活动会话里的一台设备。
type ChatGPTSessionDevice struct {
	DisplayName   string   `json:"display_name"`
	Description   string   `json:"description"`
	Platform      string   `json:"platform"`
	OSVersion     string   `json:"os_version"`
	DeviceModel   string   `json:"device_model"`
	Clients       []string `json:"clients"`
	Current       bool     `json:"is_current_device"`
	Trusted       bool     `json:"is_trusted_device"`
	CreatedAt     int64    `json:"created_at"`
	LastSignedIn  int64    `json:"last_signed_in_at"`
	City          string   `json:"city"`
	Region        string   `json:"region"`
	Country       string   `json:"country"`
	SessionID     string   `json:"session_id"`
	SessionIDTail string   `json:"session_id_tail"`
}

// ChatGPTSessions 是一个账号的活动会话列表（按最后登录时间倒序）。
type ChatGPTSessions struct {
	Devices   []ChatGPTSessionDevice `json:"devices"`
	FetchedAt int64                  `json:"fetched_at"`
}

type chatGPTSessionsPayload struct {
	Devices []struct {
		DisplayName       string  `json:"display_name"`
		Description       string  `json:"human_readable_description"`
		Platform          string  `json:"platform"`
		OSVersion         string  `json:"os_version"`
		DeviceModel       string  `json:"device_model"`
		IsTrusted         bool    `json:"is_trusted_device"`
		IsCurrent         bool    `json:"is_current_device"`
		SessionID         string  `json:"session_id"`
		CreatedAtSeconds  float64 `json:"session_created_at_seconds"`
		LastSignedInAt    float64 `json:"last_signed_in_timestamp_second"`
		LastSignedInCity  string  `json:"last_signed_in_city"`
		LastSignedInRegio string  `json:"last_signed_in_region_code"`
		LastSignedInCtry  string  `json:"last_signed_in_country"`
		AppSessions       []struct {
			ClientName string `json:"client_name"`
		} `json:"app_sessions"`
	} `json:"devices"`
}

// QuerySessions 读取 OpenAI OAuth 账号在 ChatGPT 上的活动会话（登录设备）。
// 和 QueryUsage 一样走共享的取令牌 / 代理 / 请求头逻辑。
func (s *OpenAIQuotaService) QuerySessions(ctx context.Context, accountID int64) (*ChatGPTSessions, error) {
	accessToken, chatGPTAccountID, proxyURL, fedRAMP, err := s.prepareUpstreamCall(ctx, accountID)
	if err != nil {
		return nil, err
	}
	client, err := s.privacyClientFactory(proxyURL)
	if err != nil {
		return nil, infraerrors.Newf(http.StatusBadGateway, "OPENAI_SESSIONS_CLIENT_ERROR", "failed to build upstream client: %v", err)
	}
	headers, _, err := s.buildCodexQuotaHeaders(ctx, accountID, accessToken, chatGPTAccountID, fedRAMP)
	if err != nil {
		return nil, infraerrors.Newf(http.StatusBadGateway, "OPENAI_SESSIONS_AUTH_FAILED", "failed to build upstream authentication: %v", err)
	}
	headers["origin"] = "https://chatgpt.com"
	headers["referer"] = "https://chatgpt.com/settings/security"

	callCtx, cancel := context.WithTimeout(ctx, openaiQuotaUpstreamTimeout)
	defer cancel()
	var payload chatGPTSessionsPayload
	resp, err := client.R().SetContext(callCtx).SetHeaders(headers).SetSuccessResult(&payload).Get(chatGPTSessionsURL)
	if err != nil {
		return nil, infraerrors.Newf(http.StatusBadGateway, "OPENAI_SESSIONS_REQUEST_FAILED", "upstream request failed: %v", err)
	}
	if !resp.IsSuccessState() {
		body := truncate(s.redactQuotaErrorBody(ctx, accountID, resp.String()), 240)
		slog.Warn("openai_sessions_query_failed", "account_id", accountID, "status", resp.StatusCode, "body", body)
		return nil, infraerrors.Newf(mapUpstreamStatus(resp.StatusCode), "OPENAI_SESSIONS_UPSTREAM_ERROR", "upstream returned %d: %s", resp.StatusCode, body)
	}
	out := normalizeChatGPTSessions(payload)
	chatGPTSessionsCachePut(accountID, out)
	return out, nil
}

// ---------- 账号列表上的设备数：缓存 10 分钟，避免每次打开列表都去问 OpenAI ----------

const chatGPTSessionsCacheTTL = 10 * time.Minute

var chatGPTSessionsCache = struct {
	sync.Mutex
	m map[int64]*ChatGPTSessions
}{m: map[int64]*ChatGPTSessions{}}

func chatGPTSessionsCachePut(accountID int64, v *ChatGPTSessions) {
	chatGPTSessionsCache.Lock()
	chatGPTSessionsCache.m[accountID] = v
	chatGPTSessionsCache.Unlock()
}

func chatGPTSessionsCacheGet(accountID int64) *ChatGPTSessions {
	chatGPTSessionsCache.Lock()
	defer chatGPTSessionsCache.Unlock()
	v := chatGPTSessionsCache.m[accountID]
	if v == nil || time.Since(time.Unix(v.FetchedAt, 0)) > chatGPTSessionsCacheTTL {
		return nil
	}
	return v
}

// ChatGPTSessionsBrief 是账号列表上「设备」一列显示的概况。
// Odd 是登录地点不是最常见地点（Usual）的会话个数。
type ChatGPTSessionsBrief struct {
	N         int    `json:"n"`
	Odd       int    `json:"odd"`
	Usual     string `json:"usual"`
	FetchedAt int64  `json:"fetched_at,omitempty"`
	Error     string `json:"error,omitempty"`
}

func chatGPTSessionPlace(d ChatGPTSessionDevice) string {
	parts := make([]string, 0, 3)
	for _, p := range []string{d.City, d.Region, d.Country} {
		if p != "" {
			parts = append(parts, p)
		}
	}
	return strings.Join(parts, ", ")
}

func briefChatGPTSessions(v *ChatGPTSessions) ChatGPTSessionsBrief {
	freq := map[string]int{}
	usual, best := "", 0
	for _, d := range v.Devices {
		if p := chatGPTSessionPlace(d); p != "" {
			freq[p]++
			if freq[p] > best || (freq[p] == best && p < usual) {
				usual, best = p, freq[p]
			}
		}
	}
	odd := 0
	for _, d := range v.Devices {
		if p := chatGPTSessionPlace(d); p != "" && p != usual {
			odd++
		}
	}
	return ChatGPTSessionsBrief{N: len(v.Devices), Odd: odd, Usual: usual, FetchedAt: v.FetchedAt}
}

// SessionsSummary 给账号列表用：每个账号的登录设备数和异地个数。
// 10 分钟内查过的直接用缓存；fresh 时全部重新查。某个账号查不了只在它自己那里报错。
func (s *OpenAIQuotaService) SessionsSummary(ctx context.Context, accountIDs []int64, fresh bool) map[int64]ChatGPTSessionsBrief {
	out := make(map[int64]ChatGPTSessionsBrief, len(accountIDs))
	var mu sync.Mutex
	var wg sync.WaitGroup
	sem := make(chan struct{}, 4)
	for _, id := range accountIDs {
		if !fresh {
			if v := chatGPTSessionsCacheGet(id); v != nil {
				out[id] = briefChatGPTSessions(v)
				continue
			}
		}
		wg.Add(1)
		go func(id int64) {
			defer wg.Done()
			sem <- struct{}{}
			defer func() { <-sem }()
			v, err := s.QuerySessions(ctx, id)
			b := ChatGPTSessionsBrief{}
			if err != nil {
				b.Error = truncate(err.Error(), 160)
			} else {
				b = briefChatGPTSessions(v)
			}
			mu.Lock()
			out[id] = b
			mu.Unlock()
		}(id)
	}
	wg.Wait()
	return out
}

// RevokeSession 退出这个 ChatGPT 账号在某台设备上的登录（ChatGPT 设置 → 活动会话 → Log out）。
// 先查一遍确认这个会话还在、而且不是 sub2api 自己正在用的会话，再退出；返回退出后的列表。
func (s *OpenAIQuotaService) RevokeSession(ctx context.Context, accountID int64, sessionID string) (*ChatGPTSessions, error) {
	sessionID = strings.TrimSpace(sessionID)
	if sessionID == "" {
		return nil, infraerrors.New(http.StatusBadRequest, "OPENAI_SESSIONS_INVALID", "session_id is required")
	}
	current, err := s.QuerySessions(ctx, accountID)
	if err != nil {
		return nil, err
	}
	var target *ChatGPTSessionDevice
	for i := range current.Devices {
		if current.Devices[i].SessionID == sessionID {
			target = &current.Devices[i]
			break
		}
	}
	if target == nil {
		return nil, infraerrors.New(http.StatusNotFound, "OPENAI_SESSIONS_NOT_FOUND", "this session is no longer signed in")
	}
	if target.Current {
		return nil, infraerrors.New(http.StatusBadRequest, "OPENAI_SESSIONS_CURRENT", "this is the session sub2api itself uses; logging it out would disable the account")
	}

	accessToken, chatGPTAccountID, proxyURL, fedRAMP, err := s.prepareUpstreamCall(ctx, accountID)
	if err != nil {
		return nil, err
	}
	client, err := s.privacyClientFactory(proxyURL)
	if err != nil {
		return nil, infraerrors.Newf(http.StatusBadGateway, "OPENAI_SESSIONS_CLIENT_ERROR", "failed to build upstream client: %v", err)
	}
	headers, _, err := s.buildCodexQuotaHeaders(ctx, accountID, accessToken, chatGPTAccountID, fedRAMP)
	if err != nil {
		return nil, infraerrors.Newf(http.StatusBadGateway, "OPENAI_SESSIONS_AUTH_FAILED", "failed to build upstream authentication: %v", err)
	}
	headers["origin"] = "https://chatgpt.com"
	headers["referer"] = "https://chatgpt.com/settings/security"
	headers["content-type"] = "application/json"

	callCtx, cancel := context.WithTimeout(ctx, openaiQuotaUpstreamTimeout)
	defer cancel()
	resp, err := client.R().SetContext(callCtx).SetHeaders(headers).SetBody(map[string]string{"session_id": sessionID}).Post(chatGPTSessionsRevokeURL)
	if err != nil {
		return nil, infraerrors.Newf(http.StatusBadGateway, "OPENAI_SESSIONS_REQUEST_FAILED", "upstream request failed: %v", err)
	}
	if !resp.IsSuccessState() {
		body := truncate(s.redactQuotaErrorBody(ctx, accountID, resp.String()), 240)
		slog.Warn("openai_sessions_revoke_failed", "account_id", accountID, "status", resp.StatusCode, "body", body)
		return nil, infraerrors.Newf(mapUpstreamStatus(resp.StatusCode), "OPENAI_SESSIONS_UPSTREAM_ERROR", "upstream returned %d: %s", resp.StatusCode, body)
	}
	slog.Info("openai_sessions_revoked", "account_id", accountID, "session_tail", target.SessionIDTail, "clients", strings.Join(target.Clients, ","))
	return s.QuerySessions(ctx, accountID)
}

func normalizeChatGPTSessions(p chatGPTSessionsPayload) *ChatGPTSessions {
	out := &ChatGPTSessions{Devices: make([]ChatGPTSessionDevice, 0, len(p.Devices)), FetchedAt: time.Now().Unix()}
	for _, d := range p.Devices {
		clients := make([]string, 0, len(d.AppSessions))
		for _, a := range d.AppSessions {
			if name := strings.TrimSpace(a.ClientName); name != "" {
				clients = append(clients, name)
			}
		}
		tail := strings.TrimSpace(d.SessionID)
		if len(tail) > 6 {
			tail = tail[len(tail)-6:]
		}
		out.Devices = append(out.Devices, ChatGPTSessionDevice{
			DisplayName: d.DisplayName, Description: d.Description, Platform: d.Platform,
			OSVersion: d.OSVersion, DeviceModel: d.DeviceModel, Clients: clients,
			Current: d.IsCurrent, Trusted: d.IsTrusted,
			CreatedAt: int64(d.CreatedAtSeconds), LastSignedIn: int64(d.LastSignedInAt),
			City: d.LastSignedInCity, Region: d.LastSignedInRegio, Country: d.LastSignedInCtry,
			SessionID: strings.TrimSpace(d.SessionID), SessionIDTail: tail,
		})
	}
	sort.SliceStable(out.Devices, func(i, j int) bool { return out.Devices[i].LastSignedIn > out.Devices[j].LastSignedIn })
	return out
}
