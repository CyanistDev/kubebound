// Package app is the service behind deployed apps: create, list, status,
// events, logs, outputs, upgrade, share and delete.
package app

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"strings"
	"time"

	"kubebound/internal/authz"
	"kubebound/internal/catalog"
	"kubebound/internal/cluster"
	"kubebound/internal/crypto"
	"kubebound/internal/deploy"
	"kubebound/internal/helmengine"
	"kubebound/internal/quota"
	generalsettings "kubebound/internal/settings"
	"kubebound/internal/store"
	"kubebound/internal/template"
)

// Service implements app operations.
type Service struct {
	store       *store.Store
	catalog     *catalog.Service
	clusters    *cluster.Registry
	keys        *crypto.KeyRing
	extraLabels map[string]string
	helm        *helmengine.Renderer
	audit       catalog.Auditor

	// SubjectOf builds another user's permission subject (roles, groups);
	// quotas follow an app's owner. Set by the HTTP layer.
	SubjectOf func(ctx context.Context, userID string) (authz.Subject, error)
	// AllSubjects builds every user's subject at once (quota overview); nil = one SubjectOf call per owner.
	AllSubjects func(ctx context.Context) (map[string]authz.Subject, error)

	// Health is the background health cache for the app list (nil without clusters).
	Health *HealthCache
}

// New creates the service. extraLabels are added to every object and
// namespace (e.g. a cost centre or a test marker).
func New(s *store.Store, c *catalog.Service, clusters *cluster.Registry, keys *crypto.KeyRing, extraLabels map[string]string, helm *helmengine.Renderer, audit catalog.Auditor) *Service {
	svc := &Service{store: s, catalog: c, clusters: clusters, keys: keys, extraLabels: extraLabels, helm: helm, audit: audit}
	if clusters != nil {
		svc.Health = NewHealthCache(registrySource{clusters}, 30*time.Second)
	}
	return svc
}

var appNamePattern = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9 ._-]{0,62}$`)

// CreateInput is what a user sends to deploy a SKU.
type CreateInput struct {
	Name    string         `json:"name"`
	Cluster string         `json:"cluster"`
	Answers map[string]any `json:"answers"`
	Wait    bool           `json:"-"` // ?wait=true: apply in the request instead of the background
}

// Clusters lists the clusters a SKU may be deployed to.
func (s *Service) Clusters(ctx context.Context, skuID string) ([]string, error) {
	sku, _, _, err := s.catalog.DeployableSKU(ctx, skuID)
	if err != nil {
		return nil, err
	}
	all, err := s.clusters.Names(ctx)
	if err != nil {
		return nil, err
	}
	allowed := catalog.DecodeSettings(sku.Settings).Clusters
	if len(allowed) == 0 {
		return all, nil
	}
	var names []string
	for _, name := range all {
		for _, a := range allowed {
			if a == name {
				names = append(names, name)
			}
		}
	}
	return names, nil
}

// Create renders a SKU for the user and applies it to the cluster.
func (s *Service) Create(ctx context.Context, skuID string, in CreateInput) (store.App, error) {
	subject := catalog.SubjectFrom(ctx)
	sku, tmpl, form, err := s.catalog.DeployableSKU(ctx, skuID)
	if err != nil {
		return store.App{}, err
	}
	settings := catalog.DecodeSettings(sku.Settings)

	if !subject.Admin {
		general, err := generalsettings.Load(ctx, s.store)
		if err != nil {
			return store.App{}, err
		}
		if general.MaxAppsPerUser > 0 {
			n, err := s.store.CountActiveAppsOfOwner(ctx, subject.UserID)
			if err != nil {
				return store.App{}, err
			}
			if n >= general.MaxAppsPerUser {
				return store.App{}, &catalog.ValidationError{Message: fmt.Sprintf("you already have %d apps (limit %d); delete one first", n, general.MaxAppsPerUser)}
			}
		}
	}

	clusterName, err := s.pickCluster(ctx, skuID, in.Cluster)
	if err != nil {
		return store.App{}, err
	}
	appID, err := template.NewUUID()
	if err != nil {
		return store.App{}, err
	}
	name := strings.TrimSpace(in.Name)
	if name != "" && !appNamePattern.MatchString(name) {
		return store.App{}, &catalog.ValidationError{Message: "app name: 1-63 letters, digits, space, . _ -"}
	}

	// SKUs with approval on: store a request instead of deploying.
	needed, err := catalog.NeedsApproval(settings, in.Answers)
	if err != nil {
		return store.App{}, &catalog.ValidationError{Message: err.Error()}
	}
	if needed {
		client, err := s.clusters.Get(ctx, clusterName)
		if err != nil {
			return store.App{}, err
		}
		plan, _, err := s.render(ctx, renderInput{appID: appID, appName: name, sku: sku, tmpl: tmpl, form: form, answers: in.Answers, client: client})
		if err == nil {
			err = dryRunCheck(ctx, client, plan)
		}
		if err != nil {
			return store.App{}, err
		}
		return s.request(ctx, sku, clusterName, appID, name, in.Answers)
	}

	client, err := s.clusters.Get(ctx, clusterName)
	if err != nil {
		return store.App{}, err
	}
	return s.deployNew(ctx, deployInput{
		appID: appID, name: name, sku: sku, tmpl: tmpl, form: form, settings: settings,
		clusterName: clusterName, client: client, answers: in.Answers, wait: in.Wait,
	})
}

// deployInput is a new app to render and apply (or an approved request: existing).
type deployInput struct {
	appID, name, clusterName string
	keepName                 bool // approved request: keep the request's name
	sku                      store.SKU
	tmpl                     template.Template
	form                     template.Form
	settings                 catalog.SKUSettings
	client                   *cluster.Client
	answers                  map[string]any
	wait                     bool
	existing                 bool // the app row exists (approved request)
}

// deployNew renders, checks quotas, saves and applies a new app. The subject
// in ctx is the owner.
func (s *Service) deployNew(ctx context.Context, in deployInput) (store.App, error) {
	subject := catalog.SubjectFrom(ctx)
	plan, rendered, err := s.render(ctx, renderInput{
		appID: in.appID, appName: in.name, sku: in.sku, tmpl: in.tmpl, form: in.form, answers: in.answers, client: in.client,
	})
	if err != nil {
		return store.App{}, err
	}
	if err := dryRunCheck(ctx, in.client, plan); err != nil {
		return store.App{}, err
	}
	name := in.name
	if name == "" {
		name = rendered.Namespace
	}

	answers, _ := json.Marshal(in.answers)
	a := store.App{
		ID: in.appID, Name: name, SKUID: in.sku.ID, TemplateVersion: in.sku.TemplateVersion, Cluster: in.clusterName,
		Namespace: rendered.Namespace, CreatedNamespace: in.tmpl.Namespace.Create, OwnerID: subject.UserID,
		Answers: answers, State: store.AppDeploying, Footprint: quota.Footprint(plan.Objects),
	}
	if ttl, ok := in.settings.Lifetime(); ok {
		expires := time.Now().Add(ttl.Default)
		a.ExpiresAt = &expires
	}
	if err := s.seal(&a, rendered); err != nil {
		return store.App{}, err
	}
	// Quota check and insert under one lock, so parallel deploys cannot overspend.
	err = s.store.WithWaitLock(ctx, quotaLockKey(subject.UserID), func() error {
		if err := s.checkQuota(ctx, subject, a.ID, nil, a.Footprint); err != nil {
			return err
		}
		if in.existing {
			return s.store.ActivateApp(ctx, a)
		}
		_, err := s.store.CreateApp(ctx, a)
		return err
	})
	if err != nil {
		if errors.Is(err, store.ErrConflict) {
			return store.App{}, &catalog.ValidationError{Message: "another app already uses namespace " + a.Namespace}
		}
		return store.App{}, err
	}

	// The cluster work runs in the background (the app shows Deploying and the
	// current step); scripts can wait for it with ?wait=true.
	s.run(ctx, in.wait, func(ctx context.Context) {
		plan.Progress = s.progress(ctx, a.ID)
		inventory, applyErr := deploy.Apply(ctx, in.client, plan)
		a.Inventory = inventory
		a.State, a.Message = store.AppReady, ""
		if applyErr != nil {
			a.State, a.Message = store.AppFailed, applyErr.Error()
		}
		if err := s.store.UpdateApp(ctx, a); err != nil {
			s.audit(ctx, "app.create", "app/"+a.Name, "failed", "saving the result: "+err.Error())
			return
		}
		s.audit(ctx, "app.create", "app/"+a.Name, resultOf(applyErr), "sku "+in.sku.Name+", cluster "+in.clusterName+", namespace "+a.Namespace)
	})
	return s.store.GetApp(ctx, in.appID)
}

func (s *Service) pickCluster(ctx context.Context, skuID, wanted string) (string, error) {
	allowed, err := s.Clusters(ctx, skuID)
	if err != nil {
		return "", err
	}
	if len(allowed) == 0 {
		return "", &catalog.ValidationError{Message: "no cluster is available for this SKU"}
	}
	if wanted == "" {
		return allowed[0], nil
	}
	for _, name := range allowed {
		if name == wanted {
			return name, nil
		}
	}
	return "", &catalog.ValidationError{Message: fmt.Sprintf("cluster %q is not allowed for this SKU", wanted)}
}

// dryRunCheck asks the cluster whether it would accept every object (deploy.Check) before anything is saved, so
// YAML that Kubernetes refuses is a form error instead of an app that ends up Failed.
func dryRunCheck(ctx context.Context, client *cluster.Client, plan deploy.Plan) error {
	err := deploy.Check(ctx, client, plan)
	var refused *deploy.Refused
	if errors.As(err, &refused) {
		return &catalog.ValidationError{Message: "the cluster would refuse this: " + refused.Error()}
	}
	if err != nil {
		return fmt.Errorf("check with the cluster: %w", err)
	}
	return nil
}

func resultOf(err error) string {
	if err != nil {
		return "failed"
	}
	return "ok"
}
