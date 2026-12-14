package config

import (
	"bufio"
	"os"
	"path/filepath"
	"strings"
)

// LoadLocalEnv 加载本地配置文件，保留进程已有的环境变量。
func LoadLocalEnv() {
	paths := []string{".env", filepath.Join("backend", ".env"), filepath.Join("deploy", "studio.env"), filepath.Join("..", "deploy", "studio.env")}
	for _, path := range paths {
		file, err := os.Open(path)
		if err != nil {
			continue
		}
		scanner := bufio.NewScanner(file)
		for scanner.Scan() {
			line := strings.TrimSpace(scanner.Text())
			if line == "" || strings.HasPrefix(line, "#") {
				continue
			}
			key, value, ok := strings.Cut(line, "=")
			key, value = strings.TrimSpace(key), strings.TrimSpace(value)
			if !ok || key == "" || os.Getenv(key) != "" {
				continue
			}
			value = strings.Trim(value, "\"'")
			_ = os.Setenv(key, value)
		}
		file.Close()
	}
}
