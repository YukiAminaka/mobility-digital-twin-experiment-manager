package experiment

import (
	"crypto/rand"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"time"
)

const marker = ".active"

func newID() string {
	var b [5]byte
	rand.Read(b[:])
	return fmt.Sprintf("exp-%s-%x", time.Now().UTC().Format("20060102-150405Z"), b)
}

type Input struct {
	Memo       string            `json:"memo"`
	Conditions map[string]string `json:"conditions,omitempty"`
}

type Artifact struct {
	Path     string `json:"path"`
	Bytes    int64  `json:"bytes"`
	Verified bool   `json:"verified"`
}

type record struct {
	Input
	ID          string     `json:"experimentId"`
	State       string     `json:"state"`
	Server      string     `json:"serverUrl"`
	Delay       string     `json:"drainDelay"`
	Created     time.Time  `json:"createdAt"`
	Started     *time.Time `json:"startedAt"`
	Ended       *time.Time `json:"endedAt"`
	Stopped     *time.Time `json:"recordingStoppedAt"`
	Completed   *time.Time `json:"completedAt"`
	RideStart   *time.Time `json:"rideStartedAt"`
	RideEnd     *time.Time `json:"rideEndedAt"`
	PreviousDir string     `json:"previousRecordDirectory,omitempty"`
	Log         Artifact   `json:"unityLog"`
	Video       Artifact   `json:"recording"`
	Error       string     `json:"error,omitempty"`
}

func now() *time.Time { v := time.Now().UTC(); return &v }

func (r *record) fail(err error) {
	if err != nil {
		if r.Error != "" {
			r.Error += "\n"
		}
		r.Error += err.Error()
	}
}

func (r record) save(dir string) error {
	f, err := os.CreateTemp(dir, ".config-*.tmp")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name())
	enc := json.NewEncoder(f)
	enc.SetIndent("", "  ")
	err = enc.Encode(r)
	if err == nil {
		err = f.Sync()
	}
	if closeErr := f.Close(); err == nil {
		err = closeErr
	}
	if err != nil {
		return err
	}
	return os.Rename(f.Name(), filepath.Join(dir, "config.json"))
}

func claim(root, id string) error {
	path := filepath.Join(root, marker)
	f, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
	if err != nil {
		return err
	}
	_, err = f.WriteString(id)
	if closeErr := f.Close(); err == nil {
		err = closeErr
	}
	if err == nil {
		err = os.Mkdir(filepath.Join(root, id), 0700)
	}
	if err != nil {
		os.Remove(path)
	}
	return err
}

func (a *Artifact) inspect(dir string) error {
	a.Verified = false
	if a.Path == "" {
		return errors.New("ファイルのパスがありません")
	}
	parent, err := os.Stat(dir)
	if err != nil {
		return err
	}
	actual, err := os.Stat(filepath.Dir(a.Path))
	if err != nil || !os.SameFile(parent, actual) {
		return errors.New("実験ディレクトリ外のファイルです")
	}
	info, err := os.Lstat(a.Path)
	if err != nil {
		return err
	}
	a.Bytes = info.Size()
	if !info.Mode().IsRegular() || a.Bytes == 0 {
		return errors.New("ファイルが空か通常ファイルではありません")
	}
	a.Verified = true
	return nil
}
