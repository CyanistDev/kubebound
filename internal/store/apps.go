package store

import (
	"context"
	"encoding/json"
	"time"
)

// App states.
const (
	AppDeploying = "Deploying"
	AppReady     = "Ready" // applied; live health is read from the cluster
	AppFailed    = "Failed"
	AppDeleting  = "Deleting"
	AppRetained  = "Retained"        // deleted, volumes kept
	AppDisabled  = "Disabled"        // scaled to 0 / suspended; enable restores it
	AppPending   = "PendingApproval" // waiting for an approver; nothing rendered or applied yet
	AppRejected  = "Rejected"        // an approver said no (decision comment in DecisionComment)
)

// InventoryItem is one object KubeBound applied for an app.
type InventoryItem struct {
	APIVersion string `json:"apiVersion"`
	Kind       string `json:"kind"`
	Namespace  string `json:"namespace,omitempty"`
	Name       string `json:"name"`
}

// App is one deployment of a SKU.
type App struct {
	ID               string            `json:"id"`
	Name             string            `json:"name"`
	SKUID            string            `json:"catalogItemId"`
	SKUName          string            `json:"catalogItemName"`
	SKUDisplayName   string            `json:"catalogItemDisplayName"`
	TemplateName     string            `json:"templateName"`
	TemplateVersion  int               `json:"templateVersion"`
	Cluster          string            `json:"cluster"`
	Namespace        string            `json:"namespace"`
	CreatedNamespace bool              `json:"createdNamespace"`
	OwnerID          string            `json:"ownerId"`
	OwnerName        string            `json:"ownerName"`
	Answers          json.RawMessage   `json:"answers"`
	RandomsEnc       string            `json:"-"`
	OutputsEnc       string            `json:"-"`
	Inventory        []InventoryItem   `json:"inventory"`
	Footprint        map[string]string `json:"footprint"`       // resources this app needs (quotas)
	ExpiresAt        *time.Time        `json:"expiresAt"`       // nil = no expiry (SKU lifetime)
	Pinned           bool              `json:"pinned"`          // admin: never expires, skipped by policies
	DisabledAt       *time.Time        `json:"disabledAt"`      // set while Disabled
	Paused           map[string]int64  `json:"-"`               // values to restore on enable ("Kind/name")
	DecidedBy        string            `json:"decidedBy"`       // approver (approval SKUs)
	DecisionComment  string            `json:"decisionComment"` // approver's comment
	DecidedAt        *time.Time        `json:"decidedAt"`
	State            string            `json:"state"`
	Message          string            `json:"message"`
	CreatedAt        time.Time         `json:"createdAt"`
	UpdatedAt        time.Time         `json:"updatedAt"`
}

const appSelect = `
	SELECT a.id, a.name, a.sku_id, s.name, s.display_name, t.name, a.template_version, a.cluster, a.namespace, a.created_namespace,
	       a.owner_id, u.username, a.answers, a.randoms_enc, a.outputs_enc, a.inventory, a.state, a.message, a.created_at, a.updated_at, a.footprint, a.expires_at, a.pinned, a.disabled_at, a.paused_replicas, a.decided_by, a.decision_comment, a.decided_at
	FROM apps a JOIN skus s ON s.id = a.sku_id JOIN templates t ON t.id = s.template_id JOIN users u ON u.id = a.owner_id`

func scanApp(row Row) (App, error) {
	var a App
	var inventory, footprint, paused []byte
	err := row.Scan(&a.ID, &a.Name, &a.SKUID, &a.SKUName, &a.SKUDisplayName, &a.TemplateName, &a.TemplateVersion, &a.Cluster, &a.Namespace,
		&a.CreatedNamespace, &a.OwnerID, &a.OwnerName, &a.Answers, &a.RandomsEnc, &a.OutputsEnc, &inventory, &a.State,
		&a.Message, &a.CreatedAt, &a.UpdatedAt, &footprint, &a.ExpiresAt, &a.Pinned, &a.DisabledAt, &paused, &a.DecidedBy, &a.DecisionComment, &a.DecidedAt)
	if err != nil {
		return App{}, notFound(err)
	}
	if err = json.Unmarshal(inventory, &a.Inventory); err != nil {
		return a, err
	}
	if err = json.Unmarshal(footprint, &a.Footprint); err != nil {
		return a, err
	}
	err = json.Unmarshal(paused, &a.Paused)
	return a, err
}

// CreateApp inserts a new app in state Deploying and returns its id.
func (s *Store) CreateApp(ctx context.Context, a App) (string, error) {
	footprint, err := jsonObject(a.Footprint)
	if err != nil {
		return "", err
	}
	var id string
	err = s.pool.QueryRow(ctx, `
		INSERT INTO apps (id, name, sku_id, template_version, cluster, namespace, created_namespace, owner_id, answers, randoms_enc, outputs_enc, state, footprint, expires_at)
		VALUES (coalesce(nullif($1, '')::uuid, gen_random_uuid()), $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, $13, $14) RETURNING id`,
		a.ID, a.Name, a.SKUID, a.TemplateVersion, a.Cluster, a.Namespace, a.CreatedNamespace, a.OwnerID, a.Answers,
		a.RandomsEnc, a.OutputsEnc, a.State, footprint, a.ExpiresAt).Scan(&id)
	return id, conflict(err)
}

// UpdateApp saves everything that changes after create, upgrade or delete.
func (s *Store) UpdateApp(ctx context.Context, a App) error {
	inventory, err := json.Marshal(a.Inventory)
	if err != nil {
		return err
	}
	footprint, err := jsonObject(a.Footprint)
	if err != nil {
		return err
	}
	_, err = s.pool.Exec(ctx, `
		UPDATE apps SET template_version = $2, answers = $3, randoms_enc = $4, outputs_enc = $5, inventory = $6,
		                state = $7, message = $8, created_namespace = $9, footprint = $10, updated_at = now()
		WHERE id = $1`, a.ID, a.TemplateVersion, a.Answers, a.RandomsEnc, a.OutputsEnc, inventory, a.State, a.Message, a.CreatedNamespace, footprint)
	return err
}

// DeleteApp removes an app row (after its objects were deleted).
func (s *Store) DeleteApp(ctx context.Context, id string) error {
	_, err := s.pool.Exec(ctx, `DELETE FROM apps WHERE id = $1`, id)
	return err
}

// GetApp loads one app.
func (s *Store) GetApp(ctx context.Context, id string) (App, error) {
	return scanApp(s.pool.QueryRow(ctx, appSelect+` WHERE a.id = $1`, id))
}

// ListApps returns all apps, newest first. Permission filtering is done by the caller.
func (s *Store) ListApps(ctx context.Context) ([]App, error) {
	return queryList(ctx, s.pool, scanApp, appSelect+` ORDER BY a.created_at DESC`)
}

// ListRetainedBefore returns apps that have been Retained (deleted, volumes
// kept) since before t. The time they became Retained is their updated_at.
func (s *Store) ListRetainedBefore(ctx context.Context, t time.Time) ([]App, error) {
	return queryList(ctx, s.pool, scanApp, appSelect+` WHERE a.state = $1 AND a.updated_at < $2 ORDER BY a.updated_at`, AppRetained, t)
}

// CountActiveAppsOfOwner counts a user's apps, not counting Retained ones.
func (s *Store) CountActiveAppsOfOwner(ctx context.Context, ownerID string) (int, error) {
	var n int
	err := s.pool.QueryRow(ctx, `SELECT count(*) FROM apps WHERE owner_id = $1 AND state <> $2`, ownerID, AppRetained).Scan(&n)
	return n, err
}

// jsonObject encodes a map as a JSON object ("{}" for nil).
func jsonObject(m map[string]string) ([]byte, error) {
	if m == nil {
		return []byte("{}"), nil
	}
	return json.Marshal(m)
}

// SetAppLifecycle saves state, expiry, pin and disable data (disable, enable,
// extend, pin and the lifecycle job).
func (s *Store) SetAppLifecycle(ctx context.Context, a App) error {
	paused, err := json.Marshal(a.Paused)
	if err != nil {
		return err
	}
	if a.Paused == nil {
		paused = []byte("{}")
	}
	_, err = s.pool.Exec(ctx, `
		UPDATE apps SET state = $2, message = $3, expires_at = $4, pinned = $5, disabled_at = $6, paused_replicas = $7
		WHERE id = $1`, a.ID, a.State, a.Message, a.ExpiresAt, a.Pinned, a.DisabledAt, paused)
	return err
}

// SetAppMessage updates only the message (deploy progress) and updated_at.
func (s *Store) SetAppMessage(ctx context.Context, id, message string) error {
	_, err := s.pool.Exec(ctx, `UPDATE apps SET message = $2, updated_at = now() WHERE id = $1`, id, message)
	return err
}

// FailStuckApps marks apps Deploying since before t as Failed and returns their names.
func (s *Store) FailStuckApps(ctx context.Context, t time.Time, message string) ([]string, error) {
	return queryList(ctx, s.pool, scanString, `
		UPDATE apps SET state = $1, message = $2, updated_at = now()
		WHERE state = $3 AND updated_at < $4 RETURNING name`, AppFailed, message, AppDeploying, t)
}

// ActivateApp turns an approved request into a real app: everything the
// render produced (namespace, values, footprint, expiry) and state Deploying.
func (s *Store) ActivateApp(ctx context.Context, a App) error {
	footprint, err := jsonObject(a.Footprint)
	if err != nil {
		return err
	}
	_, err = s.pool.Exec(ctx, `
		UPDATE apps SET name = $2, template_version = $3, namespace = $4, created_namespace = $5, answers = $6,
		       randoms_enc = $7, outputs_enc = $8, footprint = $9, expires_at = $10, state = $11, message = '', updated_at = now()
		WHERE id = $1`, a.ID, a.Name, a.TemplateVersion, a.Namespace, a.CreatedNamespace, a.Answers,
		a.RandomsEnc, a.OutputsEnc, footprint, a.ExpiresAt, a.State)
	return conflict(err)
}

// DecideApp records an approver's decision (and the new state).
func (s *Store) DecideApp(ctx context.Context, id, state, by, comment string) error {
	_, err := s.pool.Exec(ctx, `
		UPDATE apps SET state = coalesce(nullif($2, ''), state), decided_by = $3, decision_comment = $4, decided_at = now(), updated_at = now()
		WHERE id = $1`, id, state, by, comment)
	return err
}

// AppCountsBySKU counts running apps (not Retained/Rejected/waiting) per SKU id.
func (s *Store) AppCountsBySKU(ctx context.Context) (map[string]int, error) {
	rows, err := s.pool.Query(ctx, `SELECT sku_id, count(*) FROM apps WHERE state NOT IN ($1, $2, $3) GROUP BY sku_id`,
		AppRetained, AppRejected, AppPending)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	counts := map[string]int{}
	for rows.Next() {
		var id string
		var n int
		if err := rows.Scan(&id, &n); err != nil {
			return nil, err
		}
		counts[id] = n
	}
	return counts, rows.Err()
}
