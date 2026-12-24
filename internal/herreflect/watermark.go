package herreflect

import (
	"encoding/json"
	"os"
	"path/filepath"
	"time"
)

// Watermark 记在各环境自己的 hermeshd 数据目录，表示上次干净完成的扫描。
type Watermark struct {
	LastScanAt       time.Time `json:"last_scan_at"`
	LastSessionCount int       `json:"last_session_count"`
}

func watermarkPath(dataDir string) string {
	return filepath.Join(dataDir, "her-reflection.json")
}

// LoadWatermark 读取该环境的水位线；没有文件时返回零值。
func LoadWatermark(dataDir string) (Watermark, error) {
	b, err := os.ReadFile(watermarkPath(dataDir))
	if err != nil {
		if os.IsNotExist(err) {
			return Watermark{}, nil
		}
		return Watermark{}, err
	}
	var w Watermark
	if err := json.Unmarshal(b, &w); err != nil {
		return Watermark{}, err
	}
	return w, nil
}

// SaveWatermark 在扫描干净完成后写入水位线。
func SaveWatermark(dataDir string, w Watermark) error {
	if err := os.MkdirAll(dataDir, 0o700); err != nil {
		return err
	}
	b, err := json.MarshalIndent(w, "", "  ")
	if err != nil {
		return err
	}
	tmp := watermarkPath(dataDir) + ".tmp"
	if err := os.WriteFile(tmp, b, 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, watermarkPath(dataDir))
}
