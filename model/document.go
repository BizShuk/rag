package model

import "time"

// Document 的狀態.
const (
	DOC_INDEXED     = "indexed"
	DOC_QUARANTINED = "quarantined" // 含疑似密鑰, 不進索引
)

// Document 是一份來源檔, 也是權限的最小單位.
type Document struct {
	ID           string   `gorm:"primaryKey;size:32"`
	KBID         string   `gorm:"column:kb_id;size:64;index"`
	Path         string   `gorm:"size:512"`
	ContentHash  string   `gorm:"size:64"` // 內容, 路徑, 切分版本與 embedding 模型的 hash
	AllowedRoles []string `gorm:"serializer:json;size:512"`
	Status       string   `gorm:"size:16"`
	Reason       string   `gorm:"size:255"` // 隔離原因; 只記規則名稱, 不記密鑰內容
	UpdatedAt    time.Time
}

// Parent 是交給 LLM 閱讀的大片段.
type Parent struct {
	ID      string `gorm:"primaryKey;size:32"`
	DocID   string `gorm:"size:32;index"`
	Heading string `gorm:"type:text"` // 章節路徑, 以 " > " 相連
	Text    string `gorm:"type:mediumtext"`
}

// Embedding 是攝取端的向量快取, key 為模型與文字的 SHA-256.
type Embedding struct {
	Hash   string `gorm:"primaryKey;size:64"`
	Vector []byte `gorm:"type:mediumblob"` // little-endian float32
}

// Child 是用於檢索的小片段, 只存在 Qdrant.
type Child struct {
	ID       string // Qdrant point id (UUID)
	ParentID string
	Heading  string
	Text     string
	Vector   []float32
}

// KB 是一個知識庫的來源與權限設定.
type KB struct {
	ID           string
	Root         string       `mapstructure:"root"`
	Include      []string     `mapstructure:"include"`
	Exclude      []string     `mapstructure:"exclude"`
	SkipDirs     []string     `mapstructure:"skip_dirs"`
	DefaultRoles []string     `mapstructure:"default_roles"`
	Restricted   []Restricted `mapstructure:"restricted"`
}

// Restricted 以路徑樣式覆寫 DefaultRoles.
type Restricted struct {
	Path  string   `mapstructure:"path"`
	Roles []string `mapstructure:"roles"`
}
