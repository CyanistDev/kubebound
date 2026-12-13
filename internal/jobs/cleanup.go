// Package jobs runs background housekeeping. Every replica starts the loop,
// but each run takes a PostgreSQL advisory lock, so only one replica works
// at a time (the app stays stateless).
package jobs

import (
	"context"
	"fmt"
	"log/slog"
	"time"

	"kubebound/internal/app"
	"kubebound/internal/settings"
	"kubebound/internal/store"
)

const (
	cleanupLockKey  = 0x6b62_636c_6561 // "kbclea": unique advisory lock id for the cleanup job
	cleanupInterval = 5 * time.Minute
	firstRunDelay   = time.Minute
)

// Auditor writes an audit event as the "system" user.
type Auditor func(ctx context.Context, action, object, result, detail string)

// Cleanup removes old audit entries and expired retained volumes.
type Cleanup struct {
	Store *store.Store
	Apps  *app.Service
	Audit Auditor
	Log   *slog.Logger
	Now   func() time.Time
	// GitSync runs the GitOps sync when its interval has passed (nil = off).
	GitSync func(ctx context.Context, now time.Time) (string, error)
	// SessionIdle is the session idle time-out (expired sessions are removed).
	SessionIdle time.Duration
}

// Result says what one run removed.
type Result struct {
	Ran           bool             `json:"ran"` // false = another replica held the lock
	AuditDeleted  int64            `json:"auditDeleted"`
	VolumesPurged []string         `json:"volumesPurged"` // app names whose retained volumes were removed
	Lifecycle     []string         `json:"lifecycle"`     // expiry/policy actions taken
	Removed       map[string]int64 `json:"removed"`       // leftover rows removed (see store.RemoveOrphans)
	Optimized     bool             `json:"optimized"`     // the database optimize ran in this pass
	Errors        []string         `json:"errors"`
}

// Loop runs the cleanup every 5 minutes until ctx ends.
func (c *Cleanup) Loop(ctx context.Context) {
	timer := time.NewTimer(firstRunDelay)
	defer timer.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-timer.C:
			res, err := c.Run(ctx)
			if err != nil {
				c.Log.Warn("cleanup failed", "error", err)
			} else if res.Ran && (res.AuditDeleted > 0 || len(res.VolumesPurged) > 0 || len(res.Lifecycle) > 0 || len(res.Removed) > 0 || res.Optimized || len(res.Errors) > 0) {
				c.Log.Info("cleanup", "audit_deleted", res.AuditDeleted, "volumes_purged", len(res.VolumesPurged), "lifecycle", len(res.Lifecycle),
					"removed", res.Removed, "optimized", res.Optimized, "errors", len(res.Errors))
			}
			timer.Reset(cleanupInterval)
		}
	}
}

// Run does one cleanup pass (also used by the "Run cleanup now" button).
func (c *Cleanup) Run(ctx context.Context) (Result, error) {
	res := Result{VolumesPurged: []string{}, Lifecycle: []string{}, Removed: map[string]int64{}, Errors: []string{}}
	ran, err := c.Store.WithLock(ctx, cleanupLockKey, func(ctx context.Context) error {
		general, err := settings.Load(ctx, c.Store)
		if err != nil {
			return err
		}
		now := c.now()

		// 1. Audit log retention.
		cutoff := now.AddDate(0, 0, -general.AuditRetentionDays)
		if res.AuditDeleted, err = c.Store.DeleteAuditBefore(ctx, cutoff); err != nil {
			return fmt.Errorf("audit cleanup: %w", err)
		}
		if res.AuditDeleted > 0 {
			c.Audit(ctx, "audit.cleanup", "", "ok", fmt.Sprintf("deleted %d entries older than %d days", res.AuditDeleted, general.AuditRetentionDays))
		}

		// 2. Expiry and lifecycle policies.
		if err := c.lifecycleRun(ctx, now, &res); err != nil {
			return fmt.Errorf("lifecycle: %w", err)
		}

		// 3. GitOps sync (if configured and due).
		if c.GitSync != nil {
			if msg, err := c.GitSync(ctx, now); err != nil {
				res.Errors = append(res.Errors, "gitops: "+err.Error())
			} else if msg != "" {
				res.Lifecycle = append(res.Lifecycle, msg)
			}
		}

		// 4. Leftover rows nobody can see (expired sessions, grants of deleted objects …).
		if res.Removed, err = c.removeOrphans(ctx, now); err != nil {
			res.Errors = append(res.Errors, "leftover rows: "+err.Error())
		}

		// 5. Database optimize when the period from Settings has passed.
		if general.DBMaintenanceHours > 0 {
			last, err := c.Store.LoadMaintenanceStatus(ctx)
			if err == nil && now.Sub(last.LastRun) >= time.Duration(general.DBMaintenanceHours)*time.Hour {
				st := c.optimize(ctx, now)
				res.Optimized = true
				if st.Error != "" {
					res.Errors = append(res.Errors, "optimize: "+st.Error)
				}
			}
		}

		// 6. Retained volumes of deleted apps (0 days = keep forever).
		if general.RetainedVolumeDays == 0 {
			return nil
		}
		expired, err := c.Store.ListRetainedBefore(ctx, now.AddDate(0, 0, -general.RetainedVolumeDays))
		if err != nil {
			return err
		}
		for _, a := range expired {
			if err := c.Apps.PurgeRetained(ctx, a); err != nil {
				res.Errors = append(res.Errors, a.Name+": "+err.Error())
				c.Audit(ctx, "app.purge", "app/"+a.Name, "failed", err.Error())
				continue
			}
			res.VolumesPurged = append(res.VolumesPurged, a.Name)
			c.Audit(ctx, "app.purge", "app/"+a.Name, "ok",
				fmt.Sprintf("retained volumes + namespace %s/%s removed after %d days", a.Cluster, a.Namespace, general.RetainedVolumeDays))
		}
		return nil
	})
	res.Ran = ran
	return res, err
}

func (c *Cleanup) removeOrphans(ctx context.Context, now time.Time) (map[string]int64, error) {
	removed, err := c.Store.RemoveOrphans(ctx, now, c.SessionIdle)
	var total int64
	for _, n := range removed {
		total += n
	}
	// Expired sessions and old failed logins are routine; other leftovers are worth an audit line.
	notable := map[string]int64{}
	for k, n := range removed {
		if k != "expired sessions" && k != "old failed logins" {
			notable[k] = n
		}
	}
	if len(notable) > 0 {
		c.Audit(ctx, "db.cleanup", "", "ok", fmt.Sprintf("removed leftover rows: %v", notable))
	}
	return removed, err
}

// optimize runs the database optimize and stores the result for Settings.
func (c *Cleanup) optimize(ctx context.Context, now time.Time) store.MaintenanceStatus {
	st := store.MaintenanceStatus{LastRun: now, Removed: map[string]int64{}}
	start := time.Now()
	st.SizeBefore, _ = c.Store.DatabaseSize(ctx)
	if removed, err := c.removeOrphans(ctx, now); err == nil {
		st.Removed = removed
	}
	if err := c.Store.Optimize(ctx); err != nil {
		st.Error = err.Error()
	}
	st.SizeAfter, _ = c.Store.DatabaseSize(ctx)
	st.DurationMs = time.Since(start).Milliseconds()
	if err := c.Store.SaveMaintenanceStatus(ctx, st); err != nil && st.Error == "" {
		st.Error = err.Error()
	}
	result := "ok"
	if st.Error != "" {
		result = "failed"
	}
	c.Audit(ctx, "db.optimize", c.Store.Kind(), result, fmt.Sprintf("size %d → %d bytes in %d ms %s", st.SizeBefore, st.SizeAfter, st.DurationMs, st.Error))
	return st
}

// OptimizeNow runs the database optimize at once (Settings → "Optimize now").
// ran is false when another replica holds the job lock.
func (c *Cleanup) OptimizeNow(ctx context.Context) (st store.MaintenanceStatus, ran bool, err error) {
	ran, err = c.Store.WithLock(ctx, cleanupLockKey, func(ctx context.Context) error {
		st = c.optimize(ctx, c.now())
		return nil
	})
	return st, ran, err
}

func (c *Cleanup) now() time.Time {
	if c.Now != nil {
		return c.Now()
	}
	return time.Now()
}
