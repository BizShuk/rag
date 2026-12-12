package ingest

import (
	"fmt"
	"slices"
	"strings"

	"github.com/spf13/viper"
	gitleaks "github.com/zricethezav/gitleaks/v8/config"
	"github.com/zricethezav/gitleaks/v8/detect"
)

// SecretScanner 以 gitleaks 的預設規則找疑似密鑰.
type SecretScanner struct{ detector *detect.Detector }

// NewSecretScanner 自己解析 gitleaks 的預設規則: detect.NewDetectorDefaultConfig 會覆寫全域 viper,
// 讓本服務的設定預設值全部消失.
func NewSecretScanner() (*SecretScanner, error) {
	v := viper.New()
	v.SetConfigType("toml")
	if err := v.ReadConfig(strings.NewReader(gitleaks.DefaultConfig)); err != nil {
		return nil, fmt.Errorf("ingest.NewSecretScanner: %w", err)
	}
	var rules gitleaks.ViperConfig
	if err := v.Unmarshal(&rules); err != nil {
		return nil, fmt.Errorf("ingest.NewSecretScanner: %w", err)
	}
	cfg, err := rules.Translate()
	if err != nil {
		return nil, fmt.Errorf("ingest.NewSecretScanner: %w", err)
	}
	return &SecretScanner{detector: detect.NewDetector(cfg)}, nil
}

// Scan 回傳命中的規則名稱與行號, 不含密鑰內容.
func (s *SecretScanner) Scan(content string) string {
	var found []string
	for _, f := range s.detector.DetectString(content) {
		if label := fmt.Sprintf("%s:L%d", f.RuleID, f.StartLine+1); !slices.Contains(found, label) {
			found = append(found, label)
		}
	}
	out := strings.Join(found, ",")
	return out[:min(len(out), 255)]
}
