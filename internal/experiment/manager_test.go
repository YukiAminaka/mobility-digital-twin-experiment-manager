package experiment

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/YukiAminaka/mobility-digital-twin-experiment-manager/internal/config"
	"github.com/YukiAminaka/mobility-digital-twin-experiment-manager/internal/obs"
)

type fakeRecorder struct {
	dir                                  string
	recording, offline, lostReply, empty bool
	stops                                int
}

func (r *fakeRecorder) Status() obs.Status {
	if r.offline {
		return obs.Status{Error: "offline"}
	}
	return obs.Status{Connected: true, Recording: r.recording}
}
func (r *fakeRecorder) Preflight() (string, error) {
	if r.recording {
		return "", errors.New("busy")
	}
	return r.dir, nil
}
func (r *fakeRecorder) SetDirectory(path string) error { r.dir = path; return nil }
func (r *fakeRecorder) Start() error {
	r.recording = true
	if r.lostReply {
		return errors.New("timeout")
	}
	return nil
}
func (r *fakeRecorder) Stop() (string, error) {
	r.stops++
	r.recording = false
	path := filepath.Join(r.dir, "video.mkv")
	data := "movie"
	if r.empty {
		data = ""
	}
	return path, os.WriteFile(path, []byte(data), 0600)
}

type fakePlayer struct {
	id, dir     string
	live, stuck bool
	readyErr    error
}

func (p *fakePlayer) Alive() bool               { return p.live }
func (p *fakePlayer) Ready(time.Duration) error { return p.readyErr }
func (p *fakePlayer) Close(time.Duration) error {
	if p.stuck {
		return errors.New("close timeout")
	}
	p.live = false
	data := fmt.Sprintf(`{"event":"session_start","experiment_id":"%s"}
{"event":"log_summary","experiment_id":"%s","recorded":1,"written":1,"dropped_logs":0,"write_errors":0}
`, p.id, p.id)
	return os.WriteFile(filepath.Join(p.dir, "unity-log.jsonl"), []byte(data), 0600)
}

func setup(t *testing.T) (*Manager, *fakeRecorder, *fakePlayer) {
	t.Helper()
	r := &fakeRecorder{dir: "original"}
	m, err := New(config.Config{Root: t.TempDir(), ServerURL: "aws-dev", Drain: 10 * time.Millisecond}, r)
	if err != nil {
		t.Fatal(err)
	}
	p := &fakePlayer{}
	m.launch = func(id string) (Player, error) {
		p.id = id
		p.dir = filepath.Join(m.cfg.Root, id)
		p.live = true
		return p, nil
	}
	return m, r, p
}

func readRecord(t *testing.T, m *Manager) record {
	t.Helper()
	data, err := os.ReadFile(filepath.Join(m.cfg.Root, m.Status().ID, "config.json"))
	if err != nil {
		t.Fatal(err)
	}
	var r record
	if err = json.Unmarshal(data, &r); err != nil {
		t.Fatal(err)
	}
	return r
}

func TestConcurrentLifecycle(t *testing.T) {
	m, r, _ := setup(t)
	var accepted atomic.Int32
	var wg sync.WaitGroup
	for range 25 {
		wg.Go(func() {
			if _, err := m.Start(Input{Memo: "試走", Conditions: map[string]string{"rate": "10 Hz"}}); err == nil {
				accepted.Add(1)
			}
		})
	}
	wg.Wait()
	m.workers.Wait()
	s := m.Status()
	if accepted.Load() != 1 || s.State != Running || !s.Unity || !s.OBS.Recording {
		t.Fatal(s, accepted.Load())
	}
	if other, err := New(m.cfg, r); err != nil || other.Status().CanStart || other.Status().ID != s.ID {
		t.Fatal("restart did not detect active trial", err)
	}
	if _, err := m.Stop("stale"); err == nil {
		t.Fatal("wrong ID accepted")
	}
	if stop, err := m.Stop(s.ID); err != nil || stop.State != Stopping {
		t.Fatal(stop, err)
	}
	if _, err := m.Stop(s.ID); err == nil {
		t.Fatal("duplicate stop accepted")
	}
	m.workers.Wait()
	result := readRecord(t, m)
	if !m.Status().CanStart || result.State != Idle || !result.Video.Verified || !result.Log.Verified || result.Memo != "試走" || result.Conditions["rate"] != "10 Hz" || result.RideStart != nil || result.RideEnd != nil || r.dir != "original" || r.stops != 1 {
		t.Fatal(result)
	}
	if result.Started == nil || result.Ended == nil || result.Stopped == nil || result.Completed == nil || result.Stopped.Sub(*result.Ended) < m.cfg.Drain || result.Ended.Before(*result.Started) {
		t.Fatal(result)
	}
	if _, err := os.Stat(filepath.Join(m.cfg.Root, marker)); !errors.Is(err, os.ErrNotExist) {
		t.Fatal("active marker remained")
	}
}

func TestFailedStart(t *testing.T) {
	for _, tc := range []string{"busy", "ready timeout", "lost reply"} {
		t.Run(tc, func(t *testing.T) {
			m, r, p := setup(t)
			switch tc {
			case "busy":
				r.recording = true
			case "ready timeout":
				p.readyErr = errors.New("timeout")
			case "lost reply":
				r.lostReply = true
			}
			m.Start(Input{})
			m.workers.Wait()
			s := m.Status()
			if s.State != Error || s.Error == "" || readRecord(t, m).Error == "" || p.live || r.stops > 0 {
				t.Fatal(s)
			}
			if tc == "busy" && (p.id != "" || !r.recording) {
				t.Fatal("disturbed existing recording")
			}
			if tc == "lost reply" {
				if s.CanStart || !s.CanStop || !r.recording {
					t.Fatal(s)
				}
				r.recording = false
				m.Stop(s.ID)
				m.workers.Wait()
			}
			if !m.Status().CanStart || r.dir != "original" {
				t.Fatal(m.Status())
			}
		})
	}
}

func TestRetryCleanup(t *testing.T) {
	m, r, p := setup(t)
	m.Start(Input{})
	m.workers.Wait()
	r.offline, p.stuck = true, true
	m.check()
	if s := m.Status(); s.State != Error || !s.CanStop || s.CanStart {
		t.Fatal(s)
	}
	m.Stop("")
	m.workers.Wait()
	first := readRecord(t, m)
	if !m.Status().CanStop || !strings.Contains(first.Error, "close timeout") || first.Completed != nil {
		t.Fatal(first)
	}
	if _, err := m.Start(Input{}); err == nil {
		t.Fatal("overlap")
	}
	r.offline, p.stuck = false, false
	m.Stop("")
	m.workers.Wait()
	last := readRecord(t, m)
	if !m.Status().CanStart || !last.Ended.Equal(*first.Ended) || !last.Video.Verified || !last.Log.Verified || last.State != Error {
		t.Fatal(last)
	}
}

func TestEmptyRecording(t *testing.T) {
	m, r, _ := setup(t)
	r.empty = true
	m.Start(Input{})
	m.Shutdown()
	v := readRecord(t, m)
	if v.State != Error || v.Video.Verified || !v.Log.Verified || v.Completed == nil {
		t.Fatal(v)
	}
}

func TestExternalRestartIsNotStopped(t *testing.T) {
	m, r, _ := setup(t)
	m.Start(Input{})
	m.workers.Wait()
	r.recording = false
	m.check()
	r.recording = true
	m.Stop("")
	m.workers.Wait()
	if r.stops != 0 || !r.recording || !m.Status().CanStop {
		t.Fatal("stopped a different recording")
	}
	r.recording = false
	m.Shutdown()
	if !m.Status().CanStart {
		t.Fatal(m.Status())
	}
}
