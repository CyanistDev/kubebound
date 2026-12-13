package app

import (
	"context"
	"errors"
	"time"

	"kubebound/internal/catalog"
	"kubebound/internal/deploy"
	"kubebound/internal/quota"
	"kubebound/internal/template"
)

// Preview is what the deploy page shows before deploying: field errors, or
// what would be created, what it counts against the quota, and whether it
// needs approval.
type Preview struct {
	OK            bool                      `json:"ok"`
	Fields        map[string]string         `json:"fields,omitempty"`
	Outputs       []template.RenderedOutput `json:"outputs,omitempty"`
	NeedsApproval bool                      `json:"needsApproval"`
	Approvers     []string                  `json:"approvers,omitempty"`
	Usage         map[string]string         `json:"usage,omitempty"`   // this app's footprint
	Quota         *PreviewQuota             `json:"quota,omitempty"`   // limits with this app added
	Objects       []ObjectRef               `json:"objects,omitempty"` // what would be created
	ClusterError  string                    `json:"clusterError,omitempty"`
}

// PreviewQuota: Exempt for admins; Lines empty when no limits apply.
type PreviewQuota struct {
	Exempt bool         `json:"exempt"`
	Lines  []quota.Line `json:"lines"`
}

// ObjectRef names one object that a deploy would create.
type ObjectRef struct {
	Kind string `json:"kind"`
	Name string `json:"name"`
}

// Preview checks answers and, when they are valid, renders against the
// cluster without applying anything. Cluster problems do not fail the call:
// they are reported in ClusterError so the form stays usable.
func (s *Service) Preview(ctx context.Context, skuID, clusterName string, answers map[string]any) (Preview, error) {
	check, err := s.catalog.CheckAnswers(ctx, skuID, answers)
	if err != nil {
		return Preview{}, err
	}
	p := Preview{OK: check.OK, Fields: check.Fields, Outputs: check.Outputs}
	if !check.OK {
		return p, nil
	}
	sku, tmpl, form, err := s.catalog.DeployableSKU(ctx, skuID)
	if err != nil {
		return Preview{}, err
	}
	settings := catalog.DecodeSettings(sku.Settings)
	if p.NeedsApproval, err = catalog.NeedsApproval(settings, answers); err != nil {
		return Preview{}, &catalog.ValidationError{Message: err.Error()}
	}
	if p.NeedsApproval {
		p.Approvers = s.catalog.ApproverNames(ctx, settings)
	}

	clusterName, err = s.pickCluster(ctx, skuID, clusterName)
	if err != nil {
		p.ClusterError = err.Error()
		return p, nil //nolint:nilerr // cluster problems are reported in the answer, the form stays usable
	}
	if msg := s.Health.KnownDown(clusterName); msg != "" {
		p.ClusterError = msg // the last health check failed: don't wait for a timeout
		return p, nil
	}
	client, err := s.clusters.Get(ctx, clusterName)
	if err != nil {
		p.ClusterError = "cluster " + clusterName + " is not reachable: " + err.Error()
		return p, nil //nolint:nilerr // reported in the answer
	}
	appID, err := template.NewUUID()
	if err != nil {
		return Preview{}, err
	}
	var plan deploy.Plan
	err = within(ctx, previewTimeout, func(ctx context.Context) error {
		var renderErr error
		plan, _, renderErr = s.render(ctx, renderInput{appID: appID, sku: sku, tmpl: tmpl, form: form, answers: answers, client: client})
		return renderErr
	})
	if errors.Is(err, context.DeadlineExceeded) {
		p.ClusterError = "cluster " + clusterName + " did not answer in time"
		return p, nil
	}
	if err != nil {
		p.ClusterError = err.Error()
		return p, nil //nolint:nilerr // reported in the answer
	}
	p.Objects = []ObjectRef{}
	for _, obj := range plan.Objects {
		kind, _ := obj["kind"].(string)
		meta, _ := obj["metadata"].(map[string]any)
		name, _ := meta["name"].(string)
		p.Objects = append(p.Objects, ObjectRef{Kind: kind, Name: name})
	}
	p.Usage = quota.Footprint(plan.Objects)
	p.Quota, err = s.previewQuota(ctx, p.Usage)
	return p, err
}

// previewQuota reports the subject's limits with this app's footprint added.
func (s *Service) previewQuota(ctx context.Context, need map[string]string) (*PreviewQuota, error) {
	subject := catalog.SubjectFrom(ctx)
	if subject.Admin {
		return &PreviewQuota{Exempt: true, Lines: []quota.Line{}}, nil
	}
	rules, err := s.store.ListQuotaRules(ctx)
	if err != nil {
		return nil, err
	}
	limits := quota.Effective(rules, subject)
	if len(limits) == 0 {
		return &PreviewQuota{Lines: []quota.Line{}}, nil
	}
	apps, err := s.store.FootprintsOfOwner(ctx, subject.UserID)
	if err != nil {
		return nil, err
	}
	return &PreviewQuota{Lines: quota.Report(limits, quota.Plus(quota.Used(apps, ""), need))}, nil
}

// previewTimeout bounds a check: some cluster calls (discovery) ignore ctx.
const previewTimeout = 8 * time.Second

// within runs fn with a deadline and returns context.DeadlineExceeded when fn
// has not finished by then, even if fn ignores its context (it keeps running
// in the background until its own calls give up).
func within(ctx context.Context, d time.Duration, fn func(context.Context) error) error {
	ctx, cancel := context.WithTimeout(ctx, d)
	defer cancel()
	done := make(chan error, 1)
	go func() { done <- fn(ctx) }()
	select {
	case err := <-done:
		return err
	case <-ctx.Done():
		return ctx.Err()
	}
}
