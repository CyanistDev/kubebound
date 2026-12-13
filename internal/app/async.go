package app

import (
	"context"
	"fmt"
	"time"

	"kubebound/internal/catalog"
	"kubebound/internal/store"
)

// applyTimeout limits one background deploy or upgrade.
const applyTimeout = 10 * time.Minute

// StuckAfter: an app still Deploying after this long was interrupted (the
// replica doing the work restarted); the cleanup job marks it Failed.
const StuckAfter = 15 * time.Minute

// run does the cluster work of a deploy or upgrade. With wait it runs in the
// request (scripts: ?wait=true); otherwise in the background, detached from
// the request (keeping the user and address for the audit log).
func (s *Service) run(ctx context.Context, wait bool, work func(ctx context.Context)) {
	if wait {
		work(ctx)
		return
	}
	background, cancel := context.WithTimeout(context.WithoutCancel(ctx), applyTimeout)
	go func() {
		defer cancel()
		work(background)
	}()
}

// progress returns a deploy.Plan progress hook that shows the step in the app's message.
func (s *Service) progress(ctx context.Context, appID string) func(done, total int, what string) {
	return func(done, total int, what string) {
		_ = s.store.SetAppMessage(ctx, appID, fmt.Sprintf("applying %d of %d: %s", done, total, what))
	}
}

// refuseWhileDeploying keeps changes away from an app that is being applied.
func refuseWhileDeploying(a store.App) error {
	if a.State == store.AppDeploying {
		return &catalog.ValidationError{Message: "the app is still being deployed; wait until it is Ready or Failed"}
	}
	return nil
}

// FailStuck marks apps that stayed Deploying too long as Failed (cleanup job).
func (s *Service) FailStuck(ctx context.Context, now time.Time) ([]string, error) {
	return s.store.FailStuckApps(ctx, now.Add(-StuckAfter), "deploy was interrupted (KubeBound restarted?); use Change / upgrade to try again")
}
