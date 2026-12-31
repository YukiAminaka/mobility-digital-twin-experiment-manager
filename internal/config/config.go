package config

import (
	"github.com/caarlos0/env/v11"
)

type Config struct {
	Server Server
}

type Server struct {
	Address string `env:"ADDRESS" envDefault:"0.0.0.0"`
	Port    string `env:"PORT" envDefault:"8080"`
}

func GetConfig() (*Config, error) {
	var cfg Config
	if err := env.Parse(&cfg); err != nil {
		return nil, err
	}

	return &cfg, nil
}
