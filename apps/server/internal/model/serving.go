package model

import "time"

// ServingFence 是显式接入的后端与最后一次受理序号。只持久化防重放游标，不存就绪或可停结论。
type ServingFence struct {
	NamespaceID uint   `gorm:"primaryKey;autoIncrement:false"`
	ServerID    string `gorm:"size:64;primaryKey"`
	IdentityID  string `gorm:"size:64;not null"`
	BootID      string `gorm:"size:36;not null" json:"-"`
	RunID       string `gorm:"size:36;not null"`
	Sequence    uint64 `gorm:"not null"`
}

func (ServingFence) TableName() string { return "serving_fence" }

// ServingOperation 保留发布排空所有权。恢复后仍保留操作号，防止迟到的排空请求重新关门。
type ServingOperation struct {
	OperationID  string `gorm:"size:36;primaryKey"`
	ServerPK     uint   `gorm:"not null;index"`
	Owner        string `gorm:"size:128;not null"`
	RequestRunID string `gorm:"size:36;not null"`
	ResumedRunID string `gorm:"size:36;not null;default:''"`
	StartedAtMs  int64  `gorm:"not null"`
	CreatedAt    time.Time
	UpdatedAt    time.Time
}

func (ServingOperation) TableName() string { return "serving_operation" }
