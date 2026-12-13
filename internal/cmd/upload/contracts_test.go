package upload

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/Life-USTC/CLI/internal/config"
	"github.com/Life-USTC/CLI/internal/specification"
	"github.com/spf13/cobra"
)

func TestSpecUploadCompleteList(t *testing.T) {
	t.Run("upload.cli-complete-list", func(t *testing.T) { specification.Run(t, acceptanceAdapter) })
}
func TestSpecUploadPicker(t *testing.T) {
	t.Run("upload.cli-picker-complete-input", func(t *testing.T) { specification.Run(t, acceptanceAdapter) })
}

func TestUploadLabelFallsBackToVisibleID(t *testing.T) {
	row := map[string]any{"id": "file+17", "filename": "\x1b[31m\x1b[0m"}
	if got := uploadLabelFromRow(row); got != "upload file+17" {
		t.Errorf("confirmation label = %q", got)
	}
}

func TestUploadListShowsFullLiteralFieldsWithoutChangingRecords(t *testing.T) {
	t.Setenv("LIFE_USTC_CONFIG_DIR", t.TempDir())
	const timestamp = "2026-12-13T00:02:00Z"
	const id = "clptest000000000000000001"
	legacy := strings.Repeat("实验报告-", 16) + "\x1b[31mA\x1b[0m\n版.pdf"
	for _, tc := range []struct {
		name, filename, display string
	}{
		{"wide", timestamp, timestamp},
		{"stacked", legacy, strings.Repeat("实验报告-", 16) + "A 版.pdf"},
		{"empty", "", ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			rows := []map[string]any{}
			if tc.filename != "" {
				rows = append(rows, map[string]any{"id": id, "filename": tc.filename, "key": "test/key", "size": 1024, "createdAt": timestamp})
			}
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.Method != "GET" || r.URL.Path != "/api/workspace/uploads" || r.URL.Query().Get("page") != "1" {
					t.Errorf("unexpected request %s %s", r.Method, r.URL)
				}
				w.Header().Set("Content-Type", "application/json")
				_ = json.NewEncoder(w).Encode(map[string]any{
					"data":       rows,
					"meta":       map[string]int{"usedBytes": 1024 * len(rows), "quotaBytes": 4096, "maxFileSizeBytes": 2048},
					"pagination": map[string]int{"page": 1, "pageSize": 100, "total": len(rows), "totalPages": 1},
				})
			}))
			defer server.Close()
			if err := config.SaveCredentials(server.URL, &config.Credential{
				AccessToken: "fixture-access", ExpiresAt: float64(time.Now().Add(time.Hour).Unix()),
			}); err != nil {
				t.Fatal(err)
			}
			for _, args := range [][]string{{}, {"ls"}, {"list"}} {
				result := specification.Execute(t, NewCmdUpload(), specification.Input{ServerURL: server.URL, Arguments: args})
				if result.Err != nil || !strings.Contains(result.Output, "Usage:") || !strings.Contains(result.Output, "4.0 KB") {
					t.Fatalf("%v: %+v", args, result)
				}
				if len(rows) == 0 {
					if !strings.Contains(result.Output, "No uploads found.") {
						t.Errorf("unexpected empty list: %q", result.Output)
					}
					continue
				}
				for _, value := range []string{id, tc.display, "1024"} {
					if !strings.Contains(result.Output, value) {
						t.Errorf("%v: missing %q in %q", args, value, result.Output)
					}
				}
				if label := uploadLabelFromRow(rows[0]); label != tc.display {
					t.Errorf("confirmation label = %q", label)
				}
			}
			result := specification.Execute(t, NewCmdUpload(), specification.Input{ServerURL: server.URL, Arguments: []string{"list"}, Format: "json"})
			var raw struct{ Data []map[string]any }
			if result.Err != nil || json.Unmarshal([]byte(result.Output), &raw) != nil || len(raw.Data) != len(rows) ||
				(len(rows) > 0 && (raw.Data[0]["filename"] != tc.filename || raw.Data[0]["id"] != id)) {
				t.Fatalf("unexpected JSON: %+v", result)
			}
		})
	}
}

func TestUploadCreatePrintsReservationKey(t *testing.T) {
	t.Setenv("LIFE_USTC_CONFIG_DIR", t.TempDir())
	file := filepath.Join(t.TempDir(), "fixture.txt")
	if err := os.WriteFile(file, []byte("hello"), 0o600); err != nil {
		t.Fatal(err)
	}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer fixture-access" {
			t.Errorf("missing fixture authorization for %s", r.URL.Path)
		}
		w.Header().Set("Content-Type", "application/json")
		switch r.Method + " " + r.URL.Path {
		case "POST /api/workspace/uploads":
			var body map[string]any
			if err := json.NewDecoder(r.Body).Decode(&body); err != nil ||
				body["filename"] != "fixture.txt" || body["size"] != "5" || body["contentType"] != "text/plain" {
				t.Errorf("unexpected reservation payload %v (%v)", body, err)
			}
			_, _ = io.WriteString(w, `{"key":"reserved-key"}`)
		case "PUT /api/workspace/uploads/object":
			body, err := io.ReadAll(r.Body)
			if err != nil || string(body) != "hello" || r.ContentLength != 5 ||
				r.URL.Query().Get("key") != "reserved-key" || r.Header.Get("Content-Type") != "text/plain" {
				t.Errorf("unexpected upload object request %s (%v)", r.URL, err)
			}
			_, _ = io.WriteString(w, `{"success":true}`)
		case "POST /api/workspace/uploads/complete":
			var body map[string]any
			if err := json.NewDecoder(r.Body).Decode(&body); err != nil ||
				body["filename"] != "fixture.txt" || body["key"] != "reserved-key" || body["contentType"] != "text/plain" {
				t.Errorf("unexpected completion payload %v (%v)", body, err)
			}
			_, _ = io.WriteString(w, `{"upload":{"id":"file-17","key":"reserved-key","filename":"fixture.txt","size":5,"createdAt":"2026-05-04T08:30:00+08:00"},"usedBytes":5,"quotaBytes":2000}`)
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(server.Close)
	if err := config.SaveCredentials(server.URL, &config.Credential{
		AccessToken: "fixture-access",
		ExpiresAt:   float64(time.Now().Add(time.Hour).Unix()),
	}); err != nil {
		t.Fatal(err)
	}
	result := specification.Execute(t, NewCmdUpload(), specification.Input{
		ServerURL: server.URL,
		Arguments: []string{"create", file},
	})
	if result.Err != nil || !strings.Contains(result.Output, "Uploaded fixture.txt (key: reserved-key)") ||
		!strings.Contains(result.Output, "Upload ID") || !strings.Contains(result.Output, "file-17") {
		t.Fatalf("unexpected output %q (%v)", result.Output, result.Err)
	}
}

func acceptanceAdapter(t *testing.T, in specification.Input) specification.Observation {
	if in.Action == "upload" {
		return specification.Execute(t, NewCmdUpload(), in)
	}
	cmd := &cobra.Command{}
	cmd.SetContext(context.Background())
	cmd.PersistentFlags().String("server", in.ServerURL, "")
	reader, writer, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	_, _ = writer.WriteString(in.Value + "\n")
	_ = writer.Close()
	old := os.Stdin
	os.Stdin = reader
	defer func() { os.Stdin = old; _ = reader.Close() }()
	var row map[string]any
	result := specification.Capture(t, in.Format, func() error { var err error; row, err = promptUploadPick(cmd, "Select upload"); return err })
	if row != nil {
		result.Data = []map[string]any{row}
	}
	return result
}
