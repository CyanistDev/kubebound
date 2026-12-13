// Package quota limits how much a user's apps may use in total: CPU, memory, volume storage, number of apps and any extended
// resource such as nvidia.com/gpu.
//
// How it works:
//   - Footprint: what one app needs, read from its rendered objects (works for
//     YAML and Helm templates alike). Per container the larger of request and
//     limit counts; pods are multiplied by replicas; PVCs count their size.
//   - Effective limits for a user, per resource: their own user rule wins;
//     otherwise the most generous of their groups' rules; otherwise the
//     default rule; otherwise unlimited.
//   - Check: used (other apps) + this app must stay within every limit.
//     Admins are not limited.
package quota

import (
	"fmt"
	"sort"
	"strings"

	"k8s.io/apimachinery/pkg/api/resource"

	"kubebound/internal/authz"
	"kubebound/internal/store"
)

// Well-known resource names. Anything containing a "/" is an extended
// resource (e.g. nvidia.com/gpu, nvidia.com/mig-1g.10gb, amd.com/gpu).
const (
	CPU     = "cpu"
	Memory  = "memory"
	Storage = "storage" // PVC sizes, incl. StatefulSet volumeClaimTemplates
	Apps    = "apps"    // number of apps
	GPU     = "nvidia.com/gpu"

	// Unlimited lets a group or user rule lift a default limit.
	Unlimited = "unlimited"
)

// Limit is one effective limit and where it came from.
type Limit struct {
	Value  string `json:"value"`  // quantity or "unlimited"
	Source string `json:"source"` // "user", "group oidc:devs", "default"
}

// Line is one resource in a usage report.
type Line struct {
	Resource string `json:"resource"`
	Used     string `json:"used"`
	Limit    string `json:"limit"`
	Source   string `json:"source"`
	// Over is true when Used is above Limit (a deploy that brings usage here is refused).
	Over bool `json:"over,omitempty"`
}

// ValidateLimits checks rule input: known or extended resource names and
// valid quantities (or "unlimited").
func ValidateLimits(limits map[string]string) error {
	for name, value := range limits {
		if !validName(name) {
			return fmt.Errorf("unknown resource %q (use cpu, memory, storage, apps or an extended resource like nvidia.com/gpu)", name)
		}
		if value == Unlimited {
			continue
		}
		q, err := resource.ParseQuantity(value)
		if err != nil {
			return fmt.Errorf("%s: %q is not a quantity (examples: 4, 500m, 8Gi)", name, value)
		}
		if q.Sign() < 0 {
			return fmt.Errorf("%s: must not be negative", name)
		}
	}
	return nil
}

func validName(name string) bool {
	switch name {
	case CPU, Memory, Storage, Apps:
		return true
	}
	return strings.Contains(name, "/") && !strings.ContainsAny(name, " \t")
}

// Effective resolves the limits that apply to a subject (see package doc).
func Effective(rules []store.QuotaRule, subject authz.Subject) map[string]Limit {
	result := map[string]Limit{}
	inGroup := map[string]bool{}
	for _, g := range subject.Groups {
		inGroup[g] = true
	}

	// 1. Default rule.
	for _, r := range rules {
		if r.SubjectKind == store.QuotaDefault {
			for name, value := range r.Limits {
				result[name] = Limit{Value: value, Source: "default"}
			}
		}
	}
	// 2. Groups replace the default; among groups the most generous wins.
	fromGroups := map[string]Limit{}
	for _, r := range rules {
		if r.SubjectKind != store.QuotaGroup || !inGroup[r.SubjectID] {
			continue
		}
		for name, value := range r.Limits {
			current, seen := fromGroups[name]
			if !seen || more(value, current.Value) {
				fromGroups[name] = Limit{Value: value, Source: "group " + r.SubjectID}
			}
		}
	}
	for name, l := range fromGroups {
		result[name] = l
	}
	// 3. The user's own rule replaces everything.
	for _, r := range rules {
		if r.SubjectKind == store.QuotaUser && r.SubjectID == subject.UserID {
			for name, value := range r.Limits {
				result[name] = Limit{Value: value, Source: "user"}
			}
		}
	}
	return result
}

// more reports whether limit a is more generous than limit b.
func more(a, b string) bool {
	if a == Unlimited {
		return b != Unlimited
	}
	if b == Unlimited {
		return false
	}
	qa := mustParse(a)
	return qa.Cmp(mustParse(b)) > 0
}

// Used sums the footprints of a user's apps, leaving out skipAppID (the app
// being upgraded). Retained apps (deleted, volumes kept) only count storage.
func Used(apps []store.OwnedFootprint, skipAppID string) map[string]string {
	total := map[string]resource.Quantity{}
	for _, a := range apps {
		if a.AppID == skipAppID {
			continue
		}
		for name, value := range a.Footprint {
			if a.State == store.AppRetained && name != Storage {
				continue
			}
			add(total, name, mustParse(value))
		}
	}
	return toStrings(total)
}

// Check returns an error listing every limit the new footprint would break.
// For an upgrade, old is the app's current footprint: a resource only fails
// if the upgrade needs more of it than before (so lowering a limit never
// blocks harmless upgrades).
func Check(limits map[string]Limit, used, old, need map[string]string) error {
	var problems []string
	for _, name := range sortedKeys(limits) {
		l := limits[name]
		if l.Value == Unlimited {
			continue
		}
		needed := mustParse(need[name])
		if needed.Cmp(mustParse(old[name])) <= 0 {
			continue
		}
		total := mustParse(used[name])
		total.Add(needed)
		if total.Cmp(mustParse(l.Value)) > 0 {
			problems = append(problems, fmt.Sprintf("%s: this app needs %s, your other apps use %s, limit %s (%s)",
				name, show(name, need[name]), show(name, used[name]), l.Value, l.Source))
		}
	}
	if len(problems) == 0 {
		return nil
	}
	return fmt.Errorf("quota exceeded: %s", strings.Join(problems, "; "))
}

// Report lists usage against limits for display (every limited resource and
// every resource in use).
func Report(limits map[string]Limit, used map[string]string) []Line {
	names := map[string]bool{}
	for n := range limits {
		names[n] = true
	}
	for n := range used {
		names[n] = true
	}
	lines := []Line{}
	for _, n := range sortedKeys(names) {
		l, limited := limits[n]
		line := Line{Resource: n, Used: show(n, used[n]), Limit: "", Source: ""}
		if limited {
			line.Limit, line.Source = l.Value, l.Source
			if l.Value != Unlimited {
				have, limit := mustParse(used[n]), mustParse(l.Value)
				line.Over = have.Cmp(limit) > 0
			}
		}
		lines = append(lines, line)
	}
	return lines
}

// Plus adds two usage maps (e.g. what is used plus what a new app needs).
func Plus(a, b map[string]string) map[string]string {
	total := map[string]resource.Quantity{}
	for _, m := range []map[string]string{a, b} {
		for name, value := range m {
			add(total, name, mustParse(value))
		}
	}
	return toStrings(total)
}

// ---- small helpers ----

func mustParse(v string) resource.Quantity {
	if v == "" {
		return resource.Quantity{}
	}
	q, err := resource.ParseQuantity(v)
	if err != nil {
		return resource.Quantity{}
	}
	return q
}

func add(total map[string]resource.Quantity, name string, q resource.Quantity) {
	t := total[name]
	t.Add(q)
	total[name] = t
}

func toStrings(m map[string]resource.Quantity) map[string]string {
	out := map[string]string{}
	for name, q := range m {
		if !q.IsZero() {
			out[name] = q.String()
		}
	}
	return out
}

// show prints a quantity readably ("0" when empty).
func show(_ string, v string) string {
	if v == "" {
		return "0"
	}
	return v
}

func sortedKeys[V any](m map[string]V) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	return keys
}
