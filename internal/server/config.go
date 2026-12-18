// Package server 是 Guildhall 的 HTTP 服務：路由、中介層、靜態檔。
package server

import (
	"bytes"
	"fmt"
	"os"

	"go.yaml.in/yaml/v3"

	"guildhall/internal/auth"
)

// Config 是整份設定檔。品牌與登入都由部署設定決定，repo 內不放任何組織的資料。
type Config struct {
	Listen   string      `yaml:"listen"`
	WebDir   string      `yaml:"web_dir"`
	Branding Branding    `yaml:"branding"`
	Auth     auth.Config `yaml:"auth"`
}

// Branding 是 GET /api/branding 回傳的內容。
type Branding struct {
	Name     string `yaml:"name" json:"name"`
	LogoURL  string `yaml:"logo_url" json:"logoUrl"`
	Color    string `yaml:"color" json:"color"`
	HomeText string `yaml:"home_text" json:"homeText"`
}

// LoadConfig 讀 YAML 設定檔。未知的欄位視為錯誤，免得打錯字被默默忽略。
func LoadConfig(path string) (Config, error) {
	raw, err := os.ReadFile(path)
	if err != nil {
		return Config{}, err
	}
	return ParseConfig(raw)
}

func ParseConfig(raw []byte) (Config, error) {
	var c Config
	dec := yaml.NewDecoder(bytes.NewReader(raw))
	dec.KnownFields(true)
	if err := dec.Decode(&c); err != nil {
		return Config{}, fmt.Errorf("設定檔格式錯誤: %w", err)
	}
	if c.Listen == "" {
		c.Listen = ":8080"
	}
	if c.WebDir == "" {
		c.WebDir = "web/dist"
	}
	if c.Branding.Name == "" {
		c.Branding.Name = "Guildhall"
	}
	return c, nil
}
