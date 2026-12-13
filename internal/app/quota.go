package app

import (
	"context"
	"errors"
	"sort"

	"kubebound/internal/authz"
	"kubebound/internal/catalog"
	"kubebound/internal/quota"
	"kubebound/internal/store"
)

// QuotaStatus is a user's usage against their limits.
type QuotaStatus struct {
	UserID   string       `json:"userId"`
	UserName string       `json:"userName,omitempty"`
	Exempt   bool         `json:"exempt"` // admins are not limited
	Lines    []quota.Line `json:"lines"`
}

// checkQuota fails with a ValidationError when the owner's apps would need
// more than their limits. old is the app's current footprint (nil for a new app).
// It must run inside s.store.WithWaitLock(quotaLockKey(owner)) together with the
// write that records the new footprint.
func (s *Service) checkQuota(ctx context.Context, owner authz.Subject, appID string, old, need map[string]string) error {
	if owner.Admin {
		return nil
	}
	rules, err := s.store.ListQuotaRules(ctx)
	if err != nil {
		return err
	}
	limits := quota.Effective(rules, owner)
	if len(limits) == 0 {
		return nil
	}
	apps, err := s.store.FootprintsOfOwner(ctx, owner.UserID)
	if err != nil {
		return err
	}
	if err := quota.Check(limits, quota.Used(apps, appID), old, need); err != nil {
		return &catalog.ValidationError{Message: err.Error()}
	}
	return nil
}

func quotaLockKey(userID string) string { return "quota/" + userID }

// ownerSubject is the permission subject of an app's owner (quotas follow the
// owner, also when someone else upgrades the app).
func (s *Service) ownerSubject(ctx context.Context, ownerID string) (authz.Subject, error) {
	actor := catalog.SubjectFrom(ctx)
	if actor.UserID == ownerID || s.SubjectOf == nil {
		return actor, nil
	}
	return s.SubjectOf(ctx, ownerID)
}

// QuotaFor reports one user's usage and limits (the user themself or an admin).
func (s *Service) QuotaFor(ctx context.Context, userID string) (QuotaStatus, error) {
	owner, err := s.ownerSubject(ctx, userID)
	if err != nil {
		return QuotaStatus{}, err
	}
	rules, err := s.store.ListQuotaRules(ctx)
	if err != nil {
		return QuotaStatus{}, err
	}
	apps, err := s.store.FootprintsOfOwner(ctx, userID)
	if err != nil {
		return QuotaStatus{}, err
	}
	return quotaStatus(userID, owner, rules, apps), nil
}

func quotaStatus(userID string, owner authz.Subject, rules []store.QuotaRule, apps []store.OwnedFootprint) QuotaStatus {
	limits := quota.Effective(rules, owner)
	if owner.Admin {
		limits = map[string]quota.Limit{}
	}
	return QuotaStatus{UserID: userID, UserName: owner.Name, Exempt: owner.Admin, Lines: quota.Report(limits, quota.Used(apps, ""))}
}

// QuotaOverview reports usage for every user who owns apps (admin page).
func (s *Service) QuotaOverview(ctx context.Context) ([]QuotaStatus, error) {
	if s.AllSubjects != nil {
		return s.quotaOverviewAtOnce(ctx)
	}
	owners, err := s.store.AppOwners(ctx)
	if err != nil {
		return nil, err
	}
	list := []QuotaStatus{}
	for _, id := range owners {
		status, err := s.QuotaFor(ctx, id)
		if err != nil && !errors.Is(err, store.ErrNotFound) {
			return nil, err
		}
		if err == nil {
			list = append(list, status)
		}
	}
	return list, nil
}

// quotaOverviewAtOnce: the same report with a fixed number of queries (rules, all footprints, all subjects),
// by user name.
func (s *Service) quotaOverviewAtOnce(ctx context.Context) ([]QuotaStatus, error) {
	rules, err := s.store.ListQuotaRules(ctx)
	if err != nil {
		return nil, err
	}
	footprints, err := s.store.AllFootprints(ctx)
	if err != nil {
		return nil, err
	}
	subjects, err := s.AllSubjects(ctx)
	if err != nil {
		return nil, err
	}
	actor := catalog.SubjectFrom(ctx)
	list := []QuotaStatus{}
	for ownerID, apps := range footprints {
		owner, ok := subjects[ownerID]
		if !ok {
			continue // owner no longer exists
		}
		if ownerID == actor.UserID {
			owner = actor
		}
		list = append(list, quotaStatus(ownerID, owner, rules, apps))
	}
	sort.Slice(list, func(i, j int) bool { return list[i].UserName < list[j].UserName })
	return list, nil
}
