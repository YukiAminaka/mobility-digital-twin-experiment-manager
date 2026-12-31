package unity

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"
)

type Process struct {
	cmd     *exec.Cmd
	done    chan struct{}
	err     error // done を閉じてから参照する
	dir, id string
}

func Launch(exe, root, id, server string) (*Process, error) {
	cmd := exec.Command(exe, "-experimentId", id, "-experimentLogDir", root, "-serverUrl", server)
	cmd.Dir = filepath.Dir(exe)
	for _, entry := range os.Environ() {
		key, _, _ := strings.Cut(entry, "=")
		if !strings.EqualFold(key, "OBS_PASSWORD") {
			cmd.Env = append(cmd.Env, entry)
		}
	}
	if err := cmd.Start(); err != nil {
		return nil, err
	}
	p := &Process{cmd: cmd, done: make(chan struct{}), dir: filepath.Join(root, id), id: id}
	go func() { p.err = cmd.Wait(); close(p.done) }()
	return p, nil
}

func (p *Process) Alive() bool {
	select {
	case <-p.done:
		return false
	default:
		return true
	}
}

func (p *Process) Ready(timeout time.Duration) error {
	timer := time.NewTimer(timeout)
	defer timer.Stop()
	tick := time.NewTicker(200 * time.Millisecond)
	defer tick.Stop()
	for {
		select {
		case <-p.done:
			return errors.New("Unity が準備中に終了しました")
		case <-timer.C:
			return errors.New("Unity の session_start を確認できませんでした")
		case <-tick.C:
			if started(p.dir, p.id) && p.Alive() {
				return nil
			}
		}
	}
}

func (p *Process) Close(timeout time.Duration) error {
	if !p.Alive() {
		return p.err
	}
	if err := requestClose(p.cmd.Process); err != nil && p.Alive() {
		return err
	}
	select {
	case <-p.done:
		return p.err
	case <-time.After(timeout):
		return fmt.Errorf("Unity (PID %d) が終了しません。ウィンドウを確認してください", p.cmd.Process.Pid)
	}
}
