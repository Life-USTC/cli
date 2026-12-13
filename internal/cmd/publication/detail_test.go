package publication

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/Life-USTC/CLI/internal/specification"
)

func TestPublicationFilesUseConfiguredServerAndKeepRawData(t *testing.T) {
	t.Setenv("LIFE_USTC_CONFIG_DIR", t.TempDir())
	const (
		basePath = "/proxy%20space/a%2Fb"
		title    = "暑期值班与教室预约安排"
		body     = "请查阅随附的两个文件。\r\n凭证入场。"
		source   = "https://news.example.edu.cn/2026%20notice?a=x%2Fy&b=1#files"
	)
	digest := strings.Repeat("a", 64)
	file := "/api/publications/objects/asset/" + digest
	external := "https://files.example.edu.cn/%E5%81%87%20%E6%9C%9F.pdf?v=1%2B2"
	var calls atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		w.Header().Set("Content-Type", "application/json")
		if r.Method != http.MethodGet || r.URL.EscapedPath() != basePath+"/api/publications/notice" || r.Header.Get("Authorization") != "" {
			t.Errorf("unexpected request %s %s", r.Method, r.URL)
		}
		_ = json.NewEncoder(w).Encode(map[string]any{
			"id": "notice", "publicationType": "notice", "canonicalUrl": source,
			"source": map[string]string{"name": "教务处", "organizationLevel": "office"},
			"revision": map[string]any{
				"title": title, "category": title, "bodyText": body, "summary": body, "sourcePageUrl": source,
				"objects": []map[string]any{
					{"kind": "asset", "sha256": digest, "filename": "暑期值班.pdf", "altText": "Other label", "contentType": "application/pdf",
						"size": 0, "status": "verified", "url": file, "sourceUrl": "https://source.invalid/private-import"},
					{"kind": "media", "altText": "示意图", "contentType": "image/png", "size": 128, "status": "linked", "url": external},
				},
			},
		})
	}))
	defer server.Close()
	run := func(format string) string {
		t.Helper()
		got := specification.Execute(t, NewCmdPublication(), specification.Input{
			ServerURL: server.URL + basePath + "///", Arguments: []string{"get", "notice"}, Format: format,
		})
		if got.Err != nil {
			t.Fatal(got.Err)
		}
		return got.Output
	}
	out := run("table")
	for _, want := range []string{title, source, "请查阅随附的两个文件。\n凭证入场。", "1. 暑期值班.pdf", "2. 示意图",
		"\n" + server.URL + basePath + file + "\n", "\n" + external + "\n", "application/pdf", "0 bytes · verified", "128 bytes · linked"} {
		if strings.Count(out, want) != 1 {
			t.Errorf("expected one %q in %q", want, out)
		}
	}
	if strings.Index(out, file) > strings.Index(out, external) || strings.Contains(out, "private-import") || strings.Contains(out, "Other label") {
		t.Fatalf("wrong file ordering, URL or name: %q", out)
	}
	var raw struct {
		Revision struct {
			Category, Summary string
			Objects           []struct{ URL, SourceURL string }
		}
	}
	if err := json.Unmarshal([]byte(run("json")), &raw); err != nil {
		t.Fatal(err)
	}
	if len(raw.Revision.Objects) != 2 || raw.Revision.Objects[0].URL != file || !strings.HasSuffix(raw.Revision.Objects[0].SourceURL, "private-import") ||
		raw.Revision.Summary != body || raw.Revision.Category != title || calls.Load() != 2 {
		t.Fatalf("unexpected JSON or extra downloads: %+v, requests=%d", raw, calls.Load())
	}
}

func TestPublicationDetailKeepsDistinctTextAndRejectsUnsafeLinks(t *testing.T) {
	digest := strings.Repeat("a", 64)
	path := "/api/publications/objects/asset/" + digest
	for _, bad := range []string{
		"", "//other.example.invalid/path", "data:text/html,untrusted", "https://user:secret@example.invalid/",
		"/api/workspace/uploads/file", "https://host/base/api/calendar-feeds/private.ics",
		"https://host/base/api%2Fcalendar-feeds/private.ics", "https://host/\u202ehidden",
		path + "?other=file", path + "/../different", strings.Replace(path, "asset", "media", 1),
		"/api/publications/objects/asset/" + strings.Repeat("b", 64), "https://files.example.invalid/report\nnext",
	} {
		obj := map[string]any{"kind": "asset", "sha256": digest, "url": bad, "sourceUrl": "https://files.invalid/private"}
		if got := objectURL("https://host", obj); got != "" {
			t.Errorf("unexpected file link %q", got)
		}
	}
	got := specification.Capture(t, "table", func() error {
		printPublication("https://host", map[string]any{
			"id": "notice", "canonicalUrl": "https://example.invalid/public",
			"revision": map[string]any{
				"title": "\x1b[31m考试通知\x1b[0m", "category": "考试通知补充", "sourcePageUrl": "https://host/api/calendar-feeds/secret.ics",
				"bodyText": "报名\n现场确认", "summary": "报名", "objects": []any{
					map[string]any{"kind": "asset", "filename": "\n\u202e", "altText": "2026-07-01T00:00:00Z", "url": "//host/secret"},
					map[string]any{"kind": "media", "filename": "图一\n虚假行\u2028\u202e.png", "url": "https://host/api/workspace/uploads/secret"},
				},
			},
		})
		return nil
	})
	for _, want := range []string{"考试通知补充", "报名\n现场确认", "1. 2026-07-01T00:00:00Z", "2. 图一 虚假行  .png"} {
		if !strings.Contains(got.Output, want) {
			t.Errorf("missing %q in %q", want, got.Output)
		}
	}
	if strings.ContainsAny(got.Output, "\x1b\u202e\u2028") || strings.Contains(got.Output, "secret") ||
		strings.Count(got.Output, "报名") != 2 || strings.Count(got.Output, "File link unavailable") != 2 {
		t.Fatalf("unsafe or incomplete display: %q", got.Output)
	}
}
