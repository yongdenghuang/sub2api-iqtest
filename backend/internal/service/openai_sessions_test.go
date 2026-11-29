package service

import (
	"encoding/json"
	"testing"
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
