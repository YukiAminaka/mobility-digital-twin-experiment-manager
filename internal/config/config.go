package config

import (
	"fmt"
	"os"
	"path/filepath"
	"time"

	"github.com/caarlos0/env/v11"
)

type Config struct {
	Address      string
	OBSAddress   string
	Root         string        `env:"EXPERIMENT_ROOT" envDefault:"experiments"`
	Unity        string        `env:"UNITY_EXE,notEmpty"`
	ServerURL    string        `env:"SERVER_URL" envDefault:"aws-dev"`
	OBSPassword  string        `env:"OBS_PASSWORD"`
	ReadyTimeout time.Duration `env:"UNITY_READY_TIMEOUT" envDefault:"60s"`
	CloseTimeout time.Duration `env:"UNITY_CLOSE_TIMEOUT" envDefault:"20s"`
	Drain        time.Duration `env:"DRAIN_DELAY" envDefault:"5s"`
}

func GetConfig() (*Config, error) {
	var input struct {
		Config
		Port    uint16 `env:"PORT" envDefault:"8080"`
		OBSPort uint16 `env:"OBS_PORT" envDefault:"4455"`
	}
	if err := env.Parse(&input); err != nil {
		return nil, err
	}
	c := &input.Config
	switch {
	case input.Port == 0:
		return nil, fmt.Errorf("PORT は 1〜65535 のポート番号を指定してください")
	case input.OBSPort == 0:
		return nil, fmt.Errorf("OBS_PORT は 1〜65535 のポート番号を指定してください")
	case c.ReadyTimeout <= 0:
		return nil, fmt.Errorf("UNITY_READY_TIMEOUT は正の時間を指定してください")
	case c.CloseTimeout <= 0:
		return nil, fmt.Errorf("UNITY_CLOSE_TIMEOUT は正の時間を指定してください")
	case c.Drain < 0:
		return nil, fmt.Errorf("DRAIN_DELAY は 0 以上の時間を指定してください")
	}
	c.Address = fmt.Sprintf("127.0.0.1:%d", input.Port)
	c.OBSAddress = fmt.Sprintf("127.0.0.1:%d", input.OBSPort)

	var err error
	if c.Root, err = filepath.Abs(c.Root); err != nil {
		return nil, err
	}
	if c.Unity, err = filepath.Abs(c.Unity); err != nil {
		return nil, err
	}
	if info, err := os.Stat(c.Unity); err != nil || !info.Mode().IsRegular() {
		return nil, fmt.Errorf("UNITY_EXE のファイルが見つかりません: %s", c.Unity)
	}
	return c, nil
}
