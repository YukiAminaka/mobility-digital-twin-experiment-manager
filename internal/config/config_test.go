package config

import (
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestConfig(t *testing.T) {
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv("UNITY_EXE", exe)
	for _, key := range []string{"PORT", "OBS_PORT", "EXPERIMENT_ROOT", "DRAIN_DELAY", "UNITY_READY_TIMEOUT", "UNITY_CLOSE_TIMEOUT", "SERVER_URL", "OBS_PASSWORD"} {
		t.Setenv(key, "")
	}
	t.Setenv("ADDRESS", "0.0.0.0")
	c, err := GetConfig()
	if err != nil {
		t.Fatal(err)
	}
	if c.Address != "127.0.0.1:8080" || c.OBSAddress != "127.0.0.1:4455" || !filepath.IsAbs(c.Root) || filepath.Base(c.Root) != "experiments" {
		t.Fatal("unexpected default addresses or root")
	}
	if c.ServerURL != "aws-dev" || c.ReadyTimeout != time.Minute || c.CloseTimeout != 20*time.Second || c.Drain != 5*time.Second {
		t.Fatal("unexpected default endpoint or durations")
	}
	t.Run("overrides", func(t *testing.T) {
		t.Setenv("PORT", "9000")
		t.Setenv("OBS_PORT", "4456")
		t.Setenv("OBS_PASSWORD", "test-only")
		t.Setenv("SERVER_URL", "local")
		t.Setenv("UNITY_READY_TIMEOUT", "1m30s")
		t.Setenv("UNITY_CLOSE_TIMEOUT", "1500ms")
		t.Setenv("DRAIN_DELAY", "0s")
		c, err := GetConfig()
		if err != nil {
			t.Fatal(err)
		}
		if c.Address != "127.0.0.1:9000" || c.OBSAddress != "127.0.0.1:4456" || c.ServerURL != "local" || c.OBSPassword != "test-only" {
			t.Fatal("unexpected connection settings")
		}
		if c.ReadyTimeout != 90*time.Second || c.CloseTimeout != 1500*time.Millisecond || c.Drain != 0 {
			t.Fatal("unexpected durations")
		}
	})
	for k, v := range map[string]string{"PORT": "70000", "OBS_PORT": "0", "DRAIN_DELAY": "-1s", "UNITY_READY_TIMEOUT": "0", "UNITY_CLOSE_TIMEOUT": "bad", "UNITY_EXE": ""} {
		t.Run(k, func(t *testing.T) {
			t.Setenv(k, v)
			if _, err := GetConfig(); err == nil {
				t.Fatal("invalid configuration accepted")
			}
		})
	}
}
