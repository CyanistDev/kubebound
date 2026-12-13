// Package authz holds every permission decision in KubeBound.
// The functions are pure: callers load the subject and the object's grants,
// then ask. Handlers must never check permissions on their own.
package authz

// Subject is the logged-in user with the groups they belong to.
type Subject struct {
	UserID          string
	Name            string   // username, for audit and display only
	Groups          []string // e.g. "ldap:GPU-Users", "oidc:devs", "local:ops"
	Admin           bool
	TemplateCreator bool // may create templates
	SKUCreator      bool // may create SKUs (and read templates to build them)
	APIUser         bool // may create API keys (admins always may)
}

// SubjectKind says whether a grant is for one user or a group.
type SubjectKind string

const (
	KindUser  SubjectKind = "user"
	KindGroup SubjectKind = "group"
)

// Level is a permission level on an object.
type Level string

const (
	LevelView    Level = "view"    // App: status + non-sensitive outputs
	LevelOperate Level = "operate" // App: + logs, sensitive outputs, upgrade, disable
	LevelOwner   Level = "owner"   // App: + delete, share, transfer
	LevelDeploy  Level = "deploy"  // SKU: see in catalog and create apps
	LevelEdit    Level = "edit"    // SKU/Template: change it
)

// Grant gives a subject a level on one object.
type Grant struct {
	Kind      SubjectKind `json:"kind"`
	SubjectID string      `json:"subjectId"` // user id or group name
	Level     Level       `json:"level"`
}

// Action is something a subject wants to do.
type Action string

const (
	AppView          Action = "app.view"
	AppViewSensitive Action = "app.viewSensitive"
	AppLogs          Action = "app.logs"
	AppUpgrade       Action = "app.upgrade"
	AppDisable       Action = "app.disable"
	AppRegenerate    Action = "app.regenerate"
	AppDelete        Action = "app.delete"
	AppShare         Action = "app.share"
	AppTransfer      Action = "app.transfer"
	AppFilesRead     Action = "app.filesRead"  // storage explorer: browse and download
	AppFilesWrite    Action = "app.filesWrite" // storage explorer: upload, new folder, delete

	SKUDeploy Action = "sku.deploy"
	SKUEdit   Action = "sku.edit"
	SKUCreate Action = "sku.create"

	TemplateView   Action = "template.view"
	TemplateCreate Action = "template.create"
	TemplateEdit   Action = "template.edit"
)

// appActionLevel is the minimum App level needed for each action.
var appActionLevel = map[Action]Level{
	AppView:          LevelView,
	AppViewSensitive: LevelOperate,
	AppLogs:          LevelOperate,
	AppUpgrade:       LevelOperate,
	AppDisable:       LevelOperate,
	AppRegenerate:    LevelOperate,
	AppDelete:        LevelOwner,
	AppShare:         LevelOwner,
	AppTransfer:      LevelOwner,
	AppFilesRead:     LevelView,
	AppFilesWrite:    LevelOperate,
}

// appLevelRank orders App levels so "operate" includes "view", and so on.
var appLevelRank = map[Level]int{LevelView: 1, LevelOperate: 2, LevelOwner: 3}

// Object is what the checks need to know about a SKU, template or App.
type Object struct {
	OwnerID string // App owner, or creator of a SKU/template
	Grants  []Grant
}

// CanApp decides an action on an App. Admins can do everything.
func CanApp(s Subject, app Object, action Action) bool {
	need, known := appActionLevel[action]
	if !known {
		return false
	}
	if s.Admin {
		return true
	}
	return appLevelRank[effectiveAppLevel(s, app)] >= appLevelRank[need]
}

func effectiveAppLevel(s Subject, app Object) Level {
	if app.OwnerID != "" && app.OwnerID == s.UserID {
		return LevelOwner
	}
	best := Level("")
	for _, g := range app.Grants {
		if matches(s, g) && appLevelRank[g.Level] > appLevelRank[best] {
			best = g.Level
		}
	}
	return best
}

// CanSKU decides create/deploy/edit on a SKU. The creator can edit it;
// creating needs the SKU creator role.
func CanSKU(s Subject, sku Object, action Action) bool {
	if action == SKUCreate {
		return s.Admin || s.SKUCreator
	}
	if s.Admin {
		return action == SKUDeploy || action == SKUEdit
	}
	canEdit := sku.OwnerID == s.UserID || hasGrant(s, sku, LevelEdit)
	switch action {
	case SKUDeploy:
		return canEdit || hasGrant(s, sku, LevelDeploy)
	case SKUEdit:
		return canEdit
	default:
		return false
	}
}

// CanTemplate decides view/create/edit on templates. tmpl is ignored for
// TemplateView and TemplateCreate. SKU creators may view templates because
// they build SKUs on them.
func CanTemplate(s Subject, tmpl Object, action Action) bool {
	switch action {
	case TemplateView:
		return s.Admin || s.TemplateCreator || s.SKUCreator
	case TemplateCreate:
		return s.Admin || s.TemplateCreator
	case TemplateEdit:
		return s.Admin || (tmpl.OwnerID != "" && tmpl.OwnerID == s.UserID) || hasGrant(s, tmpl, LevelEdit)
	default:
		return false
	}
}

func hasGrant(s Subject, obj Object, level Level) bool {
	for _, g := range obj.Grants {
		if g.Level == level && matches(s, g) {
			return true
		}
	}
	return false
}

func matches(s Subject, g Grant) bool {
	switch g.Kind {
	case KindUser:
		return g.SubjectID == s.UserID
	case KindGroup:
		for _, group := range s.Groups {
			if group == g.SubjectID {
				return true
			}
		}
	}
	return false
}
