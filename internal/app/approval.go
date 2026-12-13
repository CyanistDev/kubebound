package app

import (
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"strings"

	"kubebound/internal/authz"
	"kubebound/internal/catalog"
	"kubebound/internal/store"
)

// Approval. A SKU with approval switched on turns a deploy
// into a request (state PendingApproval): answers are checked and stored,
// nothing is rendered or applied. An approver approves (the normal deploy
// then runs as the requester) or rejects with a comment.

// canApprove: admins, and users listed as "user:<username>" or in a listed group.
func canApprove(subject authz.Subject, settings catalog.SKUSettings) bool {
	if subject.Admin {
		return true
	}
	if settings.Approval == nil {
		return false
	}
	for _, who := range settings.Approval.Approvers {
		if who == "user:"+subject.Name || slices.Contains(subject.Groups, who) {
			return true
		}
	}
	return false
}

// request stores a deploy request that waits for approval.
func (s *Service) request(ctx context.Context, sku store.SKU, clusterName, appID, name string, answers map[string]any) (store.App, error) {
	subject := catalog.SubjectFrom(ctx)
	check, err := s.catalog.CheckAnswers(ctx, sku.ID, answers)
	if err != nil {
		return store.App{}, err
	}
	if len(check.Fields) > 0 {
		return store.App{}, &catalog.ValidationError{Message: "please fix the marked fields", Fields: check.Fields}
	}
	if name == "" {
		name = sku.Name + "-" + appID[:6]
	}
	raw, _ := json.Marshal(answers)
	a := store.App{ID: appID, Name: name, SKUID: sku.ID, TemplateVersion: sku.TemplateVersion, Cluster: clusterName,
		OwnerID: subject.UserID, Answers: raw, State: store.AppPending, Message: "waiting for approval"}
	if _, err := s.store.CreateApp(ctx, a); err != nil {
		return store.App{}, err
	}
	s.audit(ctx, "app.request", "app/"+name, "ok", "sku "+sku.Name+" needs approval")
	return s.store.GetApp(ctx, appID)
}

// Approve deploys a waiting request as its requester.
func (s *Service) Approve(ctx context.Context, id, comment string, wait bool) (store.App, error) {
	a, settings, err := s.pendingForApprover(ctx, id)
	if err != nil {
		return store.App{}, err
	}
	approver := catalog.SubjectFrom(ctx)
	owner, err := s.ownerSubject(ctx, a.OwnerID)
	if err != nil {
		return store.App{}, err
	}
	// Render and apply as the requester (their grants, quotas, name in templates).
	ownerCtx := catalog.WithSubject(ctx, owner)
	sku, tmpl, form, err := s.catalog.DeployableSKU(ownerCtx, a.SKUID)
	if err != nil {
		return store.App{}, fmt.Errorf("the requester can no longer deploy this item: %w", err)
	}
	var answers map[string]any
	_ = json.Unmarshal(a.Answers, &answers)
	client, err := s.clusters.Get(ctx, a.Cluster)
	if err != nil {
		return store.App{}, err
	}
	_, err = s.deployNew(ownerCtx, deployInput{
		appID: a.ID, name: a.Name, keepName: true, sku: sku, tmpl: tmpl, form: form, settings: settings,
		clusterName: a.Cluster, client: client, answers: answers, wait: wait, existing: true,
	})
	if err != nil {
		return store.App{}, err
	}
	if err := s.store.DecideApp(ctx, a.ID, "", approver.Name, comment); err != nil {
		return store.App{}, err
	}
	s.audit(ctx, "app.approve", "app/"+a.Name, "ok", comment)
	return s.store.GetApp(ctx, a.ID)
}

// Reject closes a waiting request; the requester sees the comment and can delete it.
func (s *Service) Reject(ctx context.Context, id, comment string) (store.App, error) {
	a, _, err := s.pendingForApprover(ctx, id)
	if err != nil {
		return store.App{}, err
	}
	if strings.TrimSpace(comment) == "" {
		return store.App{}, &catalog.ValidationError{Message: "please say why (comment)"}
	}
	if err := s.store.DecideApp(ctx, a.ID, store.AppRejected, catalog.SubjectFrom(ctx).Name, comment); err != nil {
		return store.App{}, err
	}
	s.audit(ctx, "app.reject", "app/"+a.Name, "ok", comment)
	return s.store.GetApp(ctx, a.ID)
}

func (s *Service) pendingForApprover(ctx context.Context, id string) (store.App, catalog.SKUSettings, error) {
	a, err := s.store.GetApp(ctx, id)
	if err != nil {
		return a, catalog.SKUSettings{}, err
	}
	sku, err := s.store.GetSKU(ctx, a.SKUID)
	if err != nil {
		return a, catalog.SKUSettings{}, err
	}
	settings := catalog.DecodeSettings(sku.Settings)
	if !canApprove(catalog.SubjectFrom(ctx), settings) {
		return a, settings, catalog.ErrForbidden
	}
	if a.State != store.AppPending {
		return a, settings, &catalog.ValidationError{Message: "this request is not waiting for approval (state " + a.State + ")"}
	}
	return a, settings, nil
}

// ApprovalItem is one request on the Approvals page.
type ApprovalItem struct {
	store.App
	CanDecide        bool   `json:"canDecide"`
	OwnerDisplayName string `json:"ownerDisplayName,omitempty"`
}

// ApprovalsView is the Approvals page: requests the subject may decide, the
// subject's own requests, and whether the subject approves anything at all.
type ApprovalsView struct {
	Waiting    []ApprovalItem `json:"waiting"`
	Mine       []ApprovalItem `json:"mine"`
	CanApprove bool           `json:"canApprove"`
}

func (s *Service) Approvals(ctx context.Context) (ApprovalsView, error) {
	subject := catalog.SubjectFrom(ctx)
	all, err := s.store.ListAppsInStates(ctx, store.AppPending, store.AppRejected)
	if err != nil {
		return ApprovalsView{}, err
	}
	canApproveAny, err := s.approvesAnything(ctx, subject)
	if err != nil {
		return ApprovalsView{}, err
	}
	result := ApprovalsView{Waiting: []ApprovalItem{}, Mine: []ApprovalItem{}, CanApprove: canApproveAny}
	display := s.displayNames(ctx)
	settingsOf := map[string]catalog.SKUSettings{}
	for _, a := range all {
		settings, ok := settingsOf[a.SKUID]
		if !ok {
			sku, err := s.store.GetSKU(ctx, a.SKUID)
			if err != nil {
				return ApprovalsView{}, err
			}
			settings = catalog.DecodeSettings(sku.Settings)
			settingsOf[a.SKUID] = settings
		}
		decide := a.State == store.AppPending && canApprove(subject, settings)
		if decide {
			result.Waiting = append(result.Waiting, ApprovalItem{App: a, CanDecide: true, OwnerDisplayName: display[a.OwnerID]})
		}
		if a.OwnerID == subject.UserID {
			result.Mine = append(result.Mine, ApprovalItem{App: a, CanDecide: decide, OwnerDisplayName: display[a.OwnerID]})
		}
	}
	return result, nil
}

// approvesAnything: admins, and anyone listed as approver on a SKU with approval on.
func (s *Service) approvesAnything(ctx context.Context, subject authz.Subject) (bool, error) {
	if subject.Admin {
		return true, nil
	}
	skus, err := s.store.ListSKUs(ctx, false)
	if err != nil {
		return false, err
	}
	for _, sku := range skus {
		settings := catalog.DecodeSettings(sku.Settings)
		if settings.Approval != nil && settings.Approval.Enabled && canApprove(subject, settings) {
			return true, nil
		}
	}
	return false, nil
}

// upgradeNeedsApproval refuses upgrades that newly meet the approval condition.
func upgradeNeedsApproval(settings catalog.SKUSettings, oldAnswers, newAnswers map[string]any) error {
	before, err := catalog.NeedsApproval(settings, oldAnswers)
	if err != nil {
		return err
	}
	after, err := catalog.NeedsApproval(settings, newAnswers)
	if err != nil {
		return err
	}
	if after && !before {
		return &catalog.ValidationError{Message: "these choices need approval; request a new app with them instead"}
	}
	return nil
}
