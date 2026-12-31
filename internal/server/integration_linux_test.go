package server

import (
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/YukiAminaka/mobility-digital-twin-experiment-manager/internal/config"
	"github.com/YukiAminaka/mobility-digital-twin-experiment-manager/internal/experiment"
	"github.com/YukiAminaka/mobility-digital-twin-experiment-manager/internal/obs"
	"github.com/gorilla/websocket"
)

// 実機を使わず、HTTP から goobs の v5 メッセージと子プロセスまで通す。
func mockOBS(t *testing.T, original string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		up := websocket.Upgrader{}
		c, err := up.Upgrade(w, r, nil)
		if err != nil {
			t.Error(err)
			return
		}
		defer c.Close()
		type object = map[string]any
		c.WriteJSON(object{"op": 0, "d": object{"rpcVersion": 1, "obsWebSocketVersion": "5.5.0"}})
		var identify struct{ Op int }
		if c.ReadJSON(&identify) != nil || identify.Op != 1 {
			t.Error("identify")
			return
		}
		c.WriteJSON(object{"op": 2, "d": object{"negotiatedRpcVersion": 1}})
		active, dir := false, original
		for {
			var req struct {
				Op int
				D  struct {
					RequestType, RequestID string
					RequestData            struct{ RecordDirectory string }
				}
			}
			if c.ReadJSON(&req) != nil {
				return
			}
			a := req.D
			data := object{}
			switch a.RequestType {
			case "GetVersion":
				data["availableRequests"] = []string{"GetRecordDirectory", "SetRecordDirectory", "GetRecordStatus", "StartRecord", "StopRecord"}
			case "GetRecordDirectory":
				data["recordDirectory"] = dir
			case "SetRecordDirectory":
				dir = a.RequestData.RecordDirectory
			case "GetRecordStatus":
				data["outputActive"] = active
			case "StartRecord":
				active = true
			case "StopRecord":
				active = false
				path := filepath.Join(dir, "test.mkv")
				if err := os.WriteFile(path, []byte("mock"), 0600); err != nil {
					t.Error(err)
				}
				data["outputPath"] = path
			default:
				t.Errorf("unexpected request %s", a.RequestType)
				return
			}
			if err := c.WriteJSON(object{"op": 7, "d": object{"requestType": a.RequestType, "requestId": a.RequestID, "requestStatus": object{"result": true, "code": 100}, "responseData": data}}); err != nil {
				return
			}
		}
	}
}

const mockUnity = `#!/bin/sh
set -eu
[ "$1" = -experimentId ] && [ "$3" = -experimentLogDir ] && [ "$5" = -serverUrl ] && [ "$6" = aws-dev ] || exit 3
[ -z "${OBS_PASSWORD:-}" ] || exit 4
file="$4/$2/unity-test.jsonl"
summary(){
 printf '{"event":"log_summary","experiment_id":"%s","recorded":1,"written":1,"dropped_logs":0,"write_errors":0}\n' "$id" >> "$file"
 exit 0
}
id="$2"
trap summary INT
printf '{"event":"session_start","experiment_id":"%s"}\n' "$id" > "$file"
for i in $(seq 1 1200); do sleep 0.1; done
`

func fixture(t *testing.T) http.Handler {
	t.Setenv("OBS_PASSWORD", "test-only")
	root := filepath.Join(t.TempDir(), "試行 1")
	exe := filepath.Join(t.TempDir(), "test unity")
	if err := os.WriteFile(exe, []byte(mockUnity), 0700); err != nil {
		t.Fatal(err)
	}
	ws := httptest.NewServer(mockOBS(t, root))
	t.Cleanup(ws.Close)
	rec := &obs.Client{Address: strings.TrimPrefix(ws.URL, "http://")}
	t.Cleanup(rec.Close)
	m, err := experiment.New(config.Config{Unity: exe, ServerURL: "aws-dev", Root: root, ReadyTimeout: 3 * time.Second, CloseTimeout: 3 * time.Second, Drain: 100 * time.Millisecond}, rec)
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() { defer close(done); m.Monitor(ctx) }()
	t.Cleanup(func() { cancel(); <-done; m.Shutdown() })
	return NewServer(m, slog.New(slog.NewTextHandler(io.Discard, nil)))
}

func TestDisconnectedPhone(t *testing.T) {
	h := fixture(t)
	request := func(method, path, body string, code int) experiment.Status {
		ctx, cancel := context.WithCancel(context.Background())
		r := httptest.NewRequestWithContext(ctx, method, path, strings.NewReader(body))
		r.Header.Set("Content-Type", "application/json")
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		cancel()
		if w.Code != code {
			t.Fatalf("%d %s", w.Code, w.Body.String())
		}
		var s experiment.Status
		if err := json.Unmarshal(w.Body.Bytes(), &s); err != nil {
			t.Fatal(err)
		}
		return s
	}
	wait := func(state string) experiment.Status {
		deadline := time.Now().Add(8 * time.Second)
		for {
			s := request("GET", "/api/status", "", 200)
			if s.State == state {
				return s
			}
			if s.State == "error" || time.Now().After(deadline) {
				t.Fatalf("waiting for %s: %+v", state, s)
			}
			time.Sleep(25 * time.Millisecond)
		}
	}
	start := request("POST", "/api/experiments/start", `{"memo":"試行 A"}`, 202)
	if start.State != "starting" {
		t.Fatal(start)
	}
	s := wait("running")
	if !s.Unity || !s.OBS.Recording || s.ID != start.ID || s.Memo != "試行 A" {
		t.Fatal(s)
	}
	request("POST", "/api/experiments/start", "{}", 409)
	request("POST", "/api/experiments/stop", `{"experimentId":"old"}`, 409)
	request("POST", "/api/experiments/stop", "{}", 202)
	if s = wait("idle"); s.Unity || s.OBS.Recording || s.Ended == nil || !s.CanStart {
		t.Fatal(s)
	}
}
