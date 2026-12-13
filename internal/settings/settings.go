// Package settings holds the general settings admins change at runtime
// (Admin → Settings). They live in the database (settings key "general"), so
// every replica sees the same values; defaults apply until an admin saves.
package settings

import (
	"context"
	"errors"
)

// General are the runtime settings.
type General struct {
	// AuditRetentionDays: audit entries older than this are deleted (min 7).
	AuditRetentionDays int `json:"auditRetentionDays"`
	// RetainedVolumeDays: volumes + namespace kept after an app was deleted
	// ("Retained") are removed after this many days. 0 = keep forever.
	RetainedVolumeDays int `json:"retainedVolumeDays"`
	// MaxAppsPerUser limits apps (not counting Retained ones) per non-admin user. 0 = unlimited.
	MaxAppsPerUser int `json:"maxAppsPerUser"`
	// DBMaintenanceHours: optimize the database every N hours (SQLite VACUUM,
	// PostgreSQL VACUUM ANALYZE). 0 = never (leftover rows are still removed).
	DBMaintenanceHours int `json:"dbMaintenanceHours"`
	// MaxUploadMB is the largest file one storage-explorer upload may have, in MiB. 0 = no limit (the volume's
	// size still limits it).
	MaxUploadMB int `json:"maxUploadMB"`
}

// Defaults are used for any value an admin never saved.
var Defaults = General{AuditRetentionDays: 365, RetainedVolumeDays: 30, MaxAppsPerUser: 0, DBMaintenanceHours: 24, MaxUploadMB: 1024}

const key = "general"

// Store is the part of store.Store this package needs.
type Store interface {
	GetSetting(ctx context.Context, key string, value any) error
	PutSetting(ctx context.Context, key string, value any) error
}

// Load returns the current settings (defaults for missing values).
func Load(ctx context.Context, s Store) (General, error) {
	g := Defaults
	err := s.GetSetting(ctx, key, &g)
	return g, err
}

// Save validates and stores the settings.
func Save(ctx context.Context, s Store, g General) error {
	if err := g.Validate(); err != nil {
		return err
	}
	return s.PutSetting(ctx, key, g)
}

// Validate checks the ranges.
func (g General) Validate() error {
	switch {
	case g.AuditRetentionDays < 7 || g.AuditRetentionDays > 3650:
		return errors.New("audit log retention must be 7-3650 days")
	case g.RetainedVolumeDays < 0 || g.RetainedVolumeDays > 3650:
		return errors.New("volume retention must be 0-3650 days (0 = keep forever)")
	case g.MaxAppsPerUser < 0 || g.MaxAppsPerUser > 10000:
		return errors.New("max apps per user must be 0-10000 (0 = unlimited)")
	case g.DBMaintenanceHours < 0 || g.DBMaintenanceHours > 720:
		return errors.New("database optimize period must be 0-720 hours (0 = never)")
	case g.MaxUploadMB < 0 || g.MaxUploadMB > 1048576:
		return errors.New("largest upload must be 0-1048576 MiB (0 = no limit)")
	}
	return nil
}
