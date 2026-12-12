package models

import "time"

// AdminAudit is one admin action in the audit trail.
type AdminAudit struct {
	ID       string  `gorm:"primaryKey;column:id"`
	ActorID  string  `gorm:"column:actor_id"`
	Action   string  `gorm:"column:action"`
	TargetID *string `gorm:"column:target_id"`
	// Detail is a JSON object.
	Detail string    `gorm:"column:detail;type:jsonb"`
	At     time.Time `gorm:"column:at"`
}

func (AdminAudit) TableName() string {
	return "admin_audit"
}
