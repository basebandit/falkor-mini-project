package config

import "fmt"

type Config struct {
	OpenAIKey   string `env:"OPENAI_API_KEY,required"`
	OpenAIModel string `env:"OPENAI_MODEL" envDefault:"gpt-4o-mini"`

	PostgresHost     string `env:"POSTGRES_HOST" envDefault:"localhost"`
	PostgresPort     int    `env:"POSTGRES_PORT" envDefault:"5432"`
	PostgresUser     string `env:"POSTGRES_USER" envDefault:"postgres"`
	PostgresPassword string `env:"POSTGRES_PASSWORD,required"`
	PostgresDB       string `env:"POSTGRES_DB" envDefault:"postgres"`

	FalkorHost string `env:"FALKOR_HOST" envDefault:"localhost"`
	FalkorPort int    `env:"FALKOR_PORT" envDefault:"6379"`

	OTelEndpoint string `env:"OTEL_EXPORTER_OTLP_ENDPOINT,required"`
	ServiceName  string `env:"SERVICE_NAME" envDefault:"falkor-mini"`

	HTTPPort string `env:"HTTP_PORT" envDefault:"8080"`
}

// PostgresDSN builds the Postgres connection string from config.
func (c *Config) PostgresDSN() string {
	return fmt.Sprintf("postgres://%s:%s@%s:%d/%s?sslmode=disable",
		c.PostgresUser, c.PostgresPassword,
		c.PostgresHost, c.PostgresPort, c.PostgresDB)
}

// FalkorAddr returns the FalkorDB host:port address.
func (c *Config) FalkorAddr() string {
	return fmt.Sprintf("%s:%d", c.FalkorHost, c.FalkorPort)
}