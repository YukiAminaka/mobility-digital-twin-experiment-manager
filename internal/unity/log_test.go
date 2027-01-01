package unity

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestLog(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "unity-20261229-123456Z-2.jsonl")
	first := `{"experiment_id":"exp-1","event":"session_start"}` + "\n"
	last := `{"experiment_id":"exp-1","event":"log_summary","recorded":1,"written":1,"dropped_logs":0,"write_errors":0}` + "\n"
	if started(dir, "exp-1") {
		t.Fatal("no log")
	}
	for _, tc := range []struct {
		name, content string
		ready, valid  bool
	}{
		{"complete", first + last, true, true},
		{"partial", first[:11], false, false},
		{"wrong id", strings.ReplaceAll(first+last, "exp-1", "exp-2"), false, false},
		{"missing", first, true, false},
		{"truncated", first + last + "{", true, false},
		{"drops", first + strings.Replace(last, "logs\":0", "logs\":1", 1), true, false},
		{"write errors", first + strings.Replace(last, "errors\":0", "errors\":1", 1), true, false},
		{"wrong count", first + strings.Replace(last, "written\":1", "written\":2", 1), true, false},
		{"duplicate summary", first + last + last, true, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if err := os.WriteFile(path, []byte(tc.content), 0600); err != nil {
				t.Fatal(err)
			}
			if started(dir, "exp-1") != tc.ready {
				t.Fatal("readiness")
			}
			got, err := Verify(dir, "exp-1")
			if got != path || (err == nil) != tc.valid {
				t.Fatal(got, err)
			}
		})
	}
}
