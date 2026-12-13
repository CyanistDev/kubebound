package app

import (
	"context"
	"errors"

	"kubebound/internal/catalog"
	"kubebound/internal/deploy"
)

// CheckPreview renders a catalog item preview against the item's first cluster and asks that cluster whether it
// would accept the objects (nothing is changed or stored). It fills preview.ClusterCheck and, on a refusal,
// preview.Problems. Editors only (EditableSKU); call it after the offline preview found no problem.
func (s *Service) CheckPreview(ctx context.Context, skuID string, in catalog.PreviewInput, preview *catalog.PreviewResult) error {
	sku, tmpl, form, err := s.catalog.EditableSKU(ctx, skuID)
	if err != nil {
		return err
	}
	if in.Form != nil {
		form = *in.Form
	}
	names, err := s.clusters.Names(ctx)
	if err != nil {
		return err
	}
	clusterName := ""
	allowed := catalog.DecodeSettings(sku.Settings).Clusters
	for _, name := range names {
		if len(allowed) == 0 || contains(allowed, name) {
			clusterName = name
			break
		}
	}
	if clusterName == "" {
		preview.ClusterCheck = "not checked with a cluster: no cluster is set for this item"
		return nil
	}
	client, err := s.clusters.Get(ctx, clusterName)
	if err != nil {
		preview.ClusterCheck = "not checked: cluster " + clusterName + " could not be reached (" + err.Error() + ")"
		return nil //nolint:nilerr // shown in the preview
	}
	plan, _, err := s.render(ctx, renderInput{appName: "preview", sku: sku, tmpl: tmpl, form: form, answers: in.Answers, client: client})
	if err != nil {
		preview.Problems = err.Error()
		preview.ClusterCheck = "refused by cluster " + clusterName
		return nil //nolint:nilerr // shown in the preview
	}
	plan.AppID = "" // a preview owns nothing: skip the "managed by this app" check
	err = deploy.Check(ctx, client, plan)
	var refused *deploy.Refused
	switch {
	case errors.As(err, &refused):
		preview.Problems = "the cluster would refuse this: " + refused.Error()
		preview.ClusterCheck = "refused by cluster " + clusterName
	case err != nil:
		preview.ClusterCheck = "not checked: cluster " + clusterName + " could not be asked (" + err.Error() + ")"
	default:
		preview.ClusterCheck = "accepted by cluster " + clusterName + " (dry run)"
	}
	return nil
}

func contains(list []string, v string) bool {
	for _, x := range list {
		if x == v {
			return true
		}
	}
	return false
}
