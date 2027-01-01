package unity

import (
	"bufio"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

type event struct {
	ID       string `json:"experiment_id"`
	Name     string `json:"event"`
	Recorded *int64 `json:"recorded"`
	Written  *int64 `json:"written"`
	Dropped  *int64 `json:"dropped_logs"`
	Errors   *int64 `json:"write_errors"`
}

func logPath(dir string) (string, error) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return "", err
	}
	var path string
	for _, e := range entries {
		if e.Type().IsRegular() && strings.HasPrefix(e.Name(), "unity-") && strings.HasSuffix(e.Name(), ".jsonl") {
			if path != "" {
				return "", errors.New("Unity ログが複数あります")
			}
			path = filepath.Join(dir, e.Name())
		}
	}
	if path == "" {
		return "", errors.New("Unity ログがありません")
	}
	return path, nil
}

func started(dir, id string) bool {
	path, err := logPath(dir)
	if err != nil {
		return false
	}
	f, err := os.Open(path)
	if err != nil {
		return false
	}
	defer f.Close()
	line, err := bufio.NewReaderSize(f, 64*1024).ReadSlice('\n')
	var e event
	return err == nil && json.Unmarshal(line, &e) == nil && e.ID == id && e.Name == "session_start"
}

// Verify は JSONL を変更せずに走査する。summary 自体は written に含まれない。
func Verify(dir, id string) (string, error) {
	path, err := logPath(dir)
	if err != nil {
		return "", err
	}
	f, err := os.Open(path)
	if err != nil {
		return path, err
	}
	defer f.Close()
	scanner := bufio.NewScanner(f)
	var n int64
	var last event
	for scanner.Scan() {
		n++
		var e event
		if json.Unmarshal(scanner.Bytes(), &e) != nil || e.ID != id || e.Name == "" || (n == 1) != (e.Name == "session_start") || last.Name == "log_summary" {
			return path, fmt.Errorf("Unity ログの %d 行目が不正です", n)
		}
		last = e
	}
	if err := scanner.Err(); err != nil {
		return path, err
	}
	if last.Name != "log_summary" || last.Recorded == nil || last.Written == nil || last.Dropped == nil || last.Errors == nil {
		return path, errors.New("Unity ログの log_summary が不完全です")
	}
	if *last.Recorded != n-1 || *last.Written != n-1 || *last.Dropped != 0 || *last.Errors != 0 {
		return path, fmt.Errorf("Unity ログに欠損があります (行数=%d recorded=%d written=%d dropped_logs=%d write_errors=%d)", n-1, *last.Recorded, *last.Written, *last.Dropped, *last.Errors)
	}
	return path, nil
}
