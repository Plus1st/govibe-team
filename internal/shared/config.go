package shared

import "time"

type ServerConfig struct {
	HTTPAddress     string        `json:"http_address"`
	DatabaseURL     string        `json:"database_url"`
	ShutdownTimeout time.Duration `json:"shutdown_timeout"`
}

func DefaultServerConfig() ServerConfig {
	return ServerConfig{
		HTTPAddress:     ":8080",
		ShutdownTimeout: 10 * time.Second,
	}
}

func (c ServerConfig) Validate() error {
	return RequireNonEmpty("server.http_address", c.HTTPAddress)
}

type CLIConfig struct {
	ServerURL string        `json:"server_url"`
	Timeout   time.Duration `json:"timeout"`
}

func DefaultCLIConfig() CLIConfig {
	return CLIConfig{
		ServerURL: "http://127.0.0.1:8080",
		Timeout:   5 * time.Second,
	}
}

func (c CLIConfig) Validate() error {
	return RequireNonEmpty("cli.server_url", c.ServerURL)
}
