// Package lifecycle holds the pure rules for app expiry (per-SKU TTL) and
// admin lifecycle policies. It decides; the app service and
// the background job act.
package lifecycle

import (
	"fmt"
	"strconv"
	"strings"
	"time"
)

// ParseDuration reads a lifetime like "12h", "7d" or "2w" (also plain Go
// durations such as "90m"). Empty = 0 (no lifetime).
func ParseDuration(s string) (time.Duration, error) {
	s = strings.TrimSpace(s)
	if s == "" {
		return 0, nil
	}
	units := map[byte]time.Duration{'d': 24 * time.Hour, 'w': 7 * 24 * time.Hour}
	if unit, ok := units[s[len(s)-1]]; ok {
		n, err := strconv.Atoi(s[:len(s)-1])
		if err != nil || n <= 0 {
			return 0, fmt.Errorf("%q: use a whole number with h, d or w, e.g. 7d", s)
		}
		return time.Duration(n) * unit, nil
	}
	d, err := time.ParseDuration(s)
	if err != nil || d <= 0 {
		return 0, fmt.Errorf("%q: use a whole number with h, d or w, e.g. 7d", s)
	}
	return d, nil
}

// TTL is a SKU's lifetime setting, parsed.
type TTL struct {
	Default  time.Duration // lifetime of a new app (0 = Max)
	Max      time.Duration // longest an owner may extend to, counted from now (0 = Default)
	OnExpiry string        // "disable" (default) or "delete"
}

// ParseTTL validates a SKU's ttl settings. ok=false means the SKU has no lifetime.
func ParseTTL(def, maxTTL, onExpiry string) (ttl TTL, ok bool, err error) {
	if ttl.Default, err = ParseDuration(def); err != nil {
		return ttl, false, fmt.Errorf("lifetime default: %w", err)
	}
	if ttl.Max, err = ParseDuration(maxTTL); err != nil {
		return ttl, false, fmt.Errorf("lifetime maxTTL: %w", err)
	}
	if ttl.Default == 0 && ttl.Max == 0 {
		return ttl, false, nil
	}
	if ttl.Default == 0 {
		ttl.Default = ttl.Max
	}
	if ttl.Max == 0 {
		ttl.Max = ttl.Default
	}
	if ttl.Default > ttl.Max {
		return ttl, false, fmt.Errorf("lifetime default (%s) is longer than maxTTL (%s)", def, maxTTL)
	}
	switch onExpiry {
	case "", ActionDisable:
		ttl.OnExpiry = ActionDisable
	case ActionDelete:
		ttl.OnExpiry = ActionDelete
	default:
		return ttl, false, fmt.Errorf("on expiry must be disable or delete")
	}
	return ttl, true, nil
}

// Actions of expiry and policies.
const (
	ActionDisable = "disable"
	ActionDelete  = "delete" // removes everything, including volumes and the namespace
)

// Age bases of a policy.
const (
	SinceCreated  = "created"
	SinceUpdated  = "updated"
	SinceDisabled = "disabled"
)

// Policy is an admin rule like "apps older than 30 days → disable".
type Policy struct {
	ID        string `json:"id"`
	Name      string `json:"name"`
	Enabled   bool   `json:"enabled"`
	Scope     Scope  `json:"scope"`
	AgeBasis  string `json:"ageBasis"` // created | updated | disabled
	AgeDays   int    `json:"ageDays"`
	Action    string `json:"action"`    // disable | delete
	GraceDays int    `json:"graceDays"` // warning shown this many days before the action
}

// Scope limits a policy; empty fields match everything.
type Scope struct {
	SKU      string `json:"catalogItem,omitempty"` // catalog item name
	Template string `json:"template,omitempty"`    // template name
	Cluster  string `json:"cluster,omitempty"`
	Owner    string `json:"owner,omitempty"` // username
	Group    string `json:"group,omitempty"` // owner is in this group, e.g. "oidc:students"
}

// Validate checks a policy before it is saved.
func (p Policy) Validate() error {
	switch {
	case strings.TrimSpace(p.Name) == "":
		return fmt.Errorf("name is required")
	case p.AgeBasis != SinceCreated && p.AgeBasis != SinceUpdated && p.AgeBasis != SinceDisabled:
		return fmt.Errorf("age must be counted since created, updated or disabled")
	case p.AgeDays < 1 || p.AgeDays > 3650:
		return fmt.Errorf("age must be 1-3650 days")
	case p.Action != ActionDisable && p.Action != ActionDelete:
		return fmt.Errorf("action must be disable or delete")
	case p.Action == ActionDisable && p.AgeBasis == SinceDisabled:
		return fmt.Errorf("a policy counting from 'disabled' can only delete")
	case p.GraceDays < 0 || p.GraceDays >= p.AgeDays && p.GraceDays > 0:
		return fmt.Errorf("grace period must be 0 or shorter than the age")
	}
	return nil
}

// Subject is what a policy needs to know about one app.
type Subject struct {
	SKU, Template, Cluster, Owner string
	OwnerGroups                   []string
	State                         string // store.App* state
	Pinned                        bool
	CreatedAt, UpdatedAt          time.Time
	DisabledAt                    *time.Time
}

// Due returns when the policy acts on the app and whether the app is
// covered at all (scope, state, pin). Disabled apps are only covered by
// delete policies; Retained/Deleting apps by none.
func (p Policy) Due(a Subject) (time.Time, bool) {
	if a.Pinned || !p.Scope.matches(a) {
		return time.Time{}, false
	}
	switch a.State {
	case "Ready", "Failed":
		if p.AgeBasis == SinceDisabled {
			return time.Time{}, false
		}
	case "Disabled":
		if p.Action != ActionDelete {
			return time.Time{}, false
		}
	default:
		return time.Time{}, false
	}
	var start time.Time
	switch p.AgeBasis {
	case SinceCreated:
		start = a.CreatedAt
	case SinceUpdated:
		start = a.UpdatedAt
	case SinceDisabled:
		if a.DisabledAt == nil {
			return time.Time{}, false
		}
		start = *a.DisabledAt
	}
	return start.AddDate(0, 0, p.AgeDays), true
}

// Status of an app against a policy at time now.
type Status int

const (
	NotCovered Status = iota
	Waiting           // covered, action later than the grace window
	Warning           // inside the grace window: show a banner
	Act               // due now
)

// Check says what to do with an app now; due is when the policy acts.
func (p Policy) Check(a Subject, now time.Time) (Status, time.Time) {
	due, ok := p.Due(a)
	switch {
	case !ok:
		return NotCovered, due
	case !now.Before(due):
		return Act, due
	case !now.Before(due.AddDate(0, 0, -p.GraceDays)) && p.GraceDays > 0:
		return Warning, due
	}
	return Waiting, due
}

func (s Scope) matches(a Subject) bool {
	if s.SKU != "" && s.SKU != a.SKU || s.Template != "" && s.Template != a.Template ||
		s.Cluster != "" && s.Cluster != a.Cluster || s.Owner != "" && s.Owner != a.Owner {
		return false
	}
	if s.Group == "" {
		return true
	}
	for _, g := range a.OwnerGroups {
		if g == s.Group {
			return true
		}
	}
	return false
}
