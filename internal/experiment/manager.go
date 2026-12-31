package experiment

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"sync"
	"time"

	"github.com/YukiAminaka/mobility-digital-twin-experiment-manager/internal/config"
	"github.com/YukiAminaka/mobility-digital-twin-experiment-manager/internal/obs"
	"github.com/YukiAminaka/mobility-digital-twin-experiment-manager/internal/unity"
)

const (
	Idle     = "idle"
	Starting = "starting"
	Running  = "running"
	Stopping = "stopping"
	Error    = "error"
)

type Player interface {
	Alive() bool
	Ready(time.Duration) error
	Close(time.Duration) error
}

type Recorder interface {
	Status() obs.Status
	Preflight() (string, error)
	SetDirectory(string) error
	Start() error
	Stop() (string, error)
}

type Status struct {
	State string `json:"state"`
	ID    string `json:"experimentId"`
	Input
	Started  *time.Time `json:"startedAt"`
	Ended    *time.Time `json:"endedAt"`
	Seconds  int64      `json:"elapsedSeconds"`
	Unity    bool       `json:"unityRunning"`
	OBS      obs.Status `json:"obs"`
	Error    string     `json:"error,omitempty"`
	CanStart bool       `json:"canStart"`
	CanStop  bool       `json:"canStop"`
}

type trial struct {
	record
	dir            string
	player         Player
	restore, owned bool
}

// 遷移中の trial はワーカーだけが更新する。HTTP は公開済みのスナップショットを読む。
type Manager struct {
	cfg     config.Config
	obs     Recorder
	launch  func(id string) (Player, error)
	mu      sync.Mutex
	workers sync.WaitGroup
	active  *trial
	status  Status
	blocked bool
}

func New(c config.Config, rec Recorder) (*Manager, error) {
	if err := os.MkdirAll(c.Root, 0700); err != nil {
		return nil, err
	}
	m := &Manager{cfg: c, obs: rec, status: Status{State: Idle}}
	m.launch = func(id string) (Player, error) {
		p, err := unity.Launch(c.Unity, c.Root, id, c.ServerURL)
		if err != nil {
			return nil, err
		}
		return p, nil
	}
	data, err := os.ReadFile(filepath.Join(c.Root, marker))
	if err == nil {
		m.blocked = true
		m.status = Status{State: Error, ID: string(data), Error: "未完了の実験があります。PC で .active と録画・ログを確認してください"}
	} else if !errors.Is(err, os.ErrNotExist) {
		return nil, err
	}
	return m, nil
}

func (m *Manager) snapshot() Status {
	s := m.status
	s.CanStart = !m.blocked && m.active == nil
	s.CanStop = m.active != nil && (s.State == Running || s.State == Error)
	if s.Started != nil {
		end := time.Now()
		if s.Ended != nil {
			end = *s.Ended
		}
		s.Seconds = max(0, int64(end.Sub(*s.Started)/time.Second))
	}
	return s
}

func (m *Manager) Status() Status {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.snapshot()
}

func (m *Manager) Start(in Input) (Status, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if !m.snapshot().CanStart {
		return m.snapshot(), errors.New("実験中、または未完了の処理があります")
	}
	id := newID()
	t := &trial{
		record: record{
			Input: in, ID: id, State: Starting, Created: time.Now().UTC(),
			Server: m.cfg.ServerURL, Delay: m.cfg.Drain.String(),
		},
		dir: filepath.Join(m.cfg.Root, id),
	}
	m.active = t
	m.status = Status{State: Starting, ID: id, Input: in, OBS: m.status.OBS}
	m.workers.Go(func() { m.start(t) })
	return m.snapshot(), nil
}

func (m *Manager) Stop(id string) (Status, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if !m.snapshot().CanStop || (id != "" && id != m.status.ID) {
		return m.snapshot(), errors.New("この実験は終了操作を受け付けられません")
	}
	t := m.active
	first := t.Ended == nil
	if first {
		t.Ended = now()
	}
	t.State = Stopping
	m.status.State = Stopping
	m.status.Ended = t.Ended
	m.workers.Go(func() {
		t.fail(t.save(t.dir))
		if first && t.Started != nil {
			time.Sleep(m.cfg.Drain)
		}
		m.finish(t)
	})
	return m.snapshot(), nil
}

func (m *Manager) publish(t *trial, release bool) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.status = Status{
		ID: t.ID, State: t.State, Input: t.Input, Started: t.Started, Ended: t.Ended,
		Error: t.Error, OBS: m.status.OBS, Unity: t.player != nil && t.player.Alive(),
	}
	if release {
		m.active = nil
	}
	if t.Error != "" {
		slog.Error("experiment", "id", t.ID, "error", t.Error)
	}
}

func (m *Manager) start(t *trial) {
	if err := claim(m.cfg.Root, t.ID); err != nil {
		t.State = Error
		t.fail(err)
		m.publish(t, true)
		return
	}
	if err := m.prepare(t); err != nil {
		t.fail(err)
		t.State = Stopping
		m.publish(t, false)
		t.fail(t.save(t.dir))
		m.finish(t)
		return
	}
	m.publish(t, false)
}

func (m *Manager) prepare(t *trial) error {
	if err := t.save(t.dir); err != nil {
		return err
	}
	if _, err := m.obs.Preflight(); err != nil {
		return err
	}
	p, err := m.launch(t.ID)
	if err != nil {
		return fmt.Errorf("Unity 起動: %w", err)
	}
	t.player = p
	m.publish(t, false)
	if err := p.Ready(m.cfg.ReadyTimeout); err != nil {
		return err
	}
	t.PreviousDir, err = m.obs.Preflight()
	if err != nil {
		return err
	}
	if err = t.save(t.dir); err != nil {
		return err
	}
	t.restore = true
	if err = m.obs.SetDirectory(t.dir); err != nil {
		return err
	}
	if !p.Alive() {
		return errors.New("録画開始前に Unity が終了しました")
	}
	if err = m.obs.Start(); err != nil {
		return err
	}
	t.owned = true
	if err := m.waitRecording(true); err != nil {
		return err
	}
	if !p.Alive() {
		return errors.New("録画開始中に Unity が終了しました")
	}
	t.Started = now()
	t.State = Running
	return t.save(t.dir)
}

func (m *Manager) probe() obs.Status {
	s := m.obs.Status()
	m.mu.Lock()
	m.status.OBS = s
	m.mu.Unlock()
	return s
}

func (m *Manager) waitRecording(want bool) error {
	deadline := time.Now().Add(10 * time.Second)
	for {
		s := m.probe()
		if !s.Connected {
			return errors.New(s.Error)
		}
		if s.Recording == want && (!want || !s.Paused) {
			return nil
		}
		if time.Now().After(deadline) {
			return fmt.Errorf("OBS の録画状態を確認できません (期待値 %t)", want)
		}
		time.Sleep(200 * time.Millisecond)
	}
}

func (m *Manager) stopOBS(t *trial) error {
	if !t.restore {
		return nil
	}
	s := m.probe()
	if !s.Connected {
		return errors.New(s.Error)
	}
	if s.Recording {
		if !t.owned {
			return errors.New("録画の開始元を特定できません。OBS で手動停止後、終了を再試行してください")
		}
		path, err := m.obs.Stop()
		if err != nil {
			return err
		}
		t.Video.Path = path
		t.owned = false
		if err = m.waitRecording(false); err != nil {
			return err
		}
		t.Stopped = now()
	} else if t.owned {
		t.owned = false
		t.fail(errors.New("OBS はすでに録画を停止しています"))
	}
	if err := m.obs.SetDirectory(t.PreviousDir); err != nil {
		return fmt.Errorf("OBS 保存先の復元: %w", err)
	}
	t.restore = false
	return nil
}

func (m *Manager) finish(t *trial) {
	t.fail(m.stopOBS(t))
	if t.player != nil {
		if !t.player.Alive() && t.Started != nil {
			t.fail(errors.New("Unity が終了要求より前に停止しました"))
		}
		t.fail(t.player.Close(m.cfg.CloseTimeout))
		if !t.player.Alive() {
			t.player = nil
			path, err := unity.Verify(t.dir, t.ID)
			t.Log.Path = path
			if err == nil {
				err = t.Log.inspect(t.dir)
			}
			t.fail(err)
		}
	}
	if t.Video.Path != "" || (t.Started != nil && !t.restore) {
		if err := t.Video.inspect(t.dir); err != nil {
			t.fail(fmt.Errorf("録画の検証: %w", err))
		}
	}
	release := !t.restore && t.player == nil
	if release {
		t.Completed = now()
	} else if t.Error == "" {
		t.fail(errors.New("停止処理が未完了です"))
	}
	t.State = Idle
	if t.Error != "" {
		t.State = Error
	}
	if err := t.save(t.dir); err != nil {
		t.fail(err)
		t.State = Error
		release = false
	}
	if release {
		if err := os.Remove(filepath.Join(m.cfg.Root, marker)); err != nil {
			t.fail(err)
			t.State = Error
			release = false
			t.fail(t.save(t.dir))
		}
	}
	m.publish(t, release)
}

// Monitor runs independently of browser polling. Do not apply a stale probe
// to a new trial or to a transition that started while OBS was responding.
func (m *Manager) Monitor(ctx context.Context) {
	tick := time.NewTicker(2 * time.Second)
	defer tick.Stop()
	for {
		m.check()
		select {
		case <-ctx.Done():
			return
		case <-tick.C:
		}
	}
}

func (m *Manager) check() {
	before := m.Status()
	if before.State == Stopping {
		return
	}
	s := m.obs.Status()
	m.mu.Lock()
	defer m.mu.Unlock()
	if before.ID != m.status.ID || before.State != m.status.State {
		return
	}
	m.status.OBS = s
	if m.active == nil || (before.State != Running && before.State != Error) {
		return
	}
	t := m.active
	m.status.Unity = t.player != nil && t.player.Alive()
	// 一度停止を観測した後の録画は、この試行が開始したものとみなさない。
	if s.Connected && !s.Recording {
		t.owned = false
	}
	if before.State == Error {
		return
	}
	switch {
	case !m.status.Unity:
		t.fail(errors.New("Unity が予期せず終了しました"))
	case !s.Connected:
		t.fail(errors.New(s.Error))
	case !s.Recording || s.Paused:
		t.fail(errors.New("OBS の録画が中断されました"))
	default:
		return
	}
	t.State = Error
	t.fail(t.save(t.dir))
	m.status.State = Error
	m.status.Error = t.Error
}

// Shutdown は HTTP の受付と監視を止めた後に呼ぶ。
func (m *Manager) Shutdown() {
	m.workers.Wait()
	if m.Status().CanStop {
		m.Stop("")
		m.workers.Wait()
	}
}
