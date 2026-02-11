package config

import (
	"log"

	"gopkg.in/ini.v1"
)

type AppConfig struct {
	Port string `ini:"port"`
}

type DBConfig struct {
	User     string `ini:"user"`
	Password string `ini:"password"`
	Host     string `ini:"host"`
	Port     string `ini:"port"`
	Name     string `ini:"name"`
}

type AuthConfig struct {
	ApiKey string `ini:"api_key"`
}

type PromotionConfig struct {
	Backend string `ini:"backend"` // memory | redis
}

type RedisConfig struct {
	Host     string `ini:"host"`
	Port     string `ini:"port"`
	Password string `ini:"password"`
}

type Config struct {
	App       AppConfig       `ini:"app"`
	Database  DBConfig        `ini:"database"`
	Auth      AuthConfig      `ini:"auth"`
	Promotion PromotionConfig `ini:"promotion"`
	Redis     RedisConfig     `ini:"redis"`
}

var Cfg *Config

func LoadConfig(path string) *Config {
	if Cfg != nil {
		return Cfg
	}

	cfg := new(Config)
	iniFile, err := ini.Load(path)
	if err != nil {
		log.Fatalf("failed to read config file: %v", err)
	}

	if err := iniFile.MapTo(cfg); err != nil {
		log.Fatalf("failed to map config: %v", err)
	}

	applyDefaults(cfg)

	Cfg = cfg
	return cfg
}

func GetConfig() *Config {
	if Cfg == nil {
		log.Fatal("config is not initialized, call LoadConfig() first")
	}
	return Cfg
}

func applyDefaults(cfg *Config) {
	if cfg.Promotion.Backend == "" {
		cfg.Promotion.Backend = "memory"
	}
}
