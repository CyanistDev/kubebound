package httpapi

import (
	"net/http"
	"time"

	"kubebound/internal/app"
	generalsettings "kubebound/internal/settings"
	"kubebound/internal/store"
)

// overview is the admin home page in one call: counts, what needs attention,
// and the setup checklist of a fresh install.
type overview struct {
	Counts    overviewCounts    `json:"counts"`
	Attention overviewAttention `json:"attention"`
	Setup     overviewSetup     `json:"setup"`
}

type overviewCounts struct {
	Apps         int `json:"apps"`
	Users        int `json:"users"`
	CatalogItems int `json:"catalogItems"`
	Templates    int `json:"templates"`
}

type overviewAttention struct {
	Unhealthy    []app.ListItem    `json:"unhealthy"`    // Degraded, or the cluster did not answer
	Stuck        []app.ListItem    `json:"stuck"`        // Failed, or Deploying for more than 10 minutes
	Pending      int               `json:"pending"`      // requests waiting for approval
	ExpiringSoon []app.ListItem    `json:"expiringSoon"` // within 3 days, not pinned
	Clusters     []overviewCluster `json:"clusters"`
	// Totals of the three lists above; each list holds at most attentionShown apps.
	UnhealthyTotal    int `json:"unhealthyTotal"`
	StuckTotal        int `json:"stuckTotal"`
	ExpiringSoonTotal int `json:"expiringSoonTotal"`
}

// attentionShown is how many apps each "needs attention" list carries; the totals count all of them.
const attentionShown = 50

func addCapped(list []app.ListItem, total *int, a app.ListItem) []app.ListItem {
	*total++
	if len(list) < attentionShown {
		list = append(list, a)
	}
	return list
}

type overviewCluster struct {
	Name      string     `json:"name"`
	OK        bool       `json:"ok"`
	Error     string     `json:"error,omitempty"`
	CheckedAt *time.Time `json:"checkedAt,omitempty"` // nil: not checked yet
}

type overviewSetup struct {
	ClusterOK         bool `json:"clusterOk"`
	HasTemplate       bool `json:"hasTemplate"`
	HasPublishedItem  bool `json:"hasPublishedItem"`
	NonAdminCanDeploy bool `json:"nonAdminCanDeploy"` // a published item has a grant
	AppURLsSet        bool `json:"appUrlsSet"`
}

func (s *Server) adminOverview(w http.ResponseWriter, r *http.Request) {
	if !s.requireAdmin(w, r) {
		return
	}
	o, err := s.buildOverview(r)
	s.respond(w, r, o, err)
}

func (s *Server) buildOverview(r *http.Request) (overview, error) {
	ctx := r.Context()
	o := overview{Attention: overviewAttention{Unhealthy: []app.ListItem{}, Stuck: []app.ListItem{},
		ExpiringSoon: []app.ListItem{}, Clusters: []overviewCluster{}}}

	// 1. Apps: counts and the attention lists.
	apps, err := s.apps.List(ctx)
	if err != nil {
		return o, err
	}
	now := time.Now()
	for _, a := range apps {
		switch {
		case a.State == store.AppPending:
			o.Attention.Pending++
		case a.State == store.AppFailed, a.State == store.AppDeploying && now.Sub(a.UpdatedAt) > 10*time.Minute:
			o.Attention.Stuck = addCapped(o.Attention.Stuck, &o.Attention.StuckTotal, a)
		case a.Health != nil && (a.Health.Unknown || a.Health.State == "Degraded"):
			o.Attention.Unhealthy = addCapped(o.Attention.Unhealthy, &o.Attention.UnhealthyTotal, a)
		}
		if a.ExpiresAt != nil && !a.Pinned && a.State != store.AppRetained && a.ExpiresAt.Sub(now) < 72*time.Hour {
			o.Attention.ExpiringSoon = addCapped(o.Attention.ExpiringSoon, &o.Attention.ExpiringSoonTotal, a)
		}
	}
	o.Counts.Apps = len(apps)

	// 2. Clusters, as the health cache last saw them.
	names, err := s.opts.Clusters.Names(ctx)
	if err != nil {
		return o, err
	}
	for _, name := range names {
		c := overviewCluster{Name: name}
		if s.apps.Health != nil {
			ok, at, msg := s.apps.Health.Reachable(name)
			c.OK, c.Error = ok, msg
			if !at.IsZero() {
				c.CheckedAt = &at
			}
		}
		o.Attention.Clusters = append(o.Attention.Clusters, c)
		o.Setup.ClusterOK = o.Setup.ClusterOK || c.OK
	}

	// 3. Catalog content and the rest of the setup checklist.
	if o.Counts.Users, err = s.opts.Store.CountUsers(ctx); err != nil {
		return o, err
	}
	templates, err := s.opts.Store.ListTemplates(ctx)
	if err != nil {
		return o, err
	}
	o.Counts.Templates = len(templates)
	o.Setup.HasTemplate = len(templates) > 0
	published, err := s.opts.Store.ListSKUs(ctx, true)
	if err != nil {
		return o, err
	}
	o.Counts.CatalogItems = len(published)
	o.Setup.HasPublishedItem = len(published) > 0
	grants, err := s.opts.Store.GrantsByObject(ctx, "sku")
	if err != nil {
		return o, err
	}
	for _, sku := range published {
		if len(grants[sku.ID]) > 0 {
			o.Setup.NonAdminCanDeploy = true
		}
	}
	urls, err := generalsettings.LoadAppURLs(ctx, s.opts.Store)
	if err != nil {
		return o, err
	}
	for _, u := range urls {
		if u.Domain != "" {
			o.Setup.AppURLsSet = true
		}
	}
	return o, nil
}
