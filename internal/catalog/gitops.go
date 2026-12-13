package catalog

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io/fs"
	"path"
	"sort"

	"sigs.k8s.io/yaml"

	"kubebound/internal/store"
)

// GitOps: templates and SKUs kept in a Git repository in the
// examples format — one folder per template with template.yaml and item-*.yaml.
// Syncing creates or updates them (a new published version only when the
// spec changed). Items missing from Git are reported, never deleted.

// ParseCatalogDir reads all template folders of a directory tree.
func ParseCatalogDir(fsys fs.FS) ([]Example, error) {
	dirs, err := fs.ReadDir(fsys, ".")
	if err != nil {
		return nil, err
	}
	list := []Example{}
	for _, dir := range dirs {
		if !dir.IsDir() {
			continue
		}
		if _, err := fs.Stat(fsys, path.Join(dir.Name(), "template.yaml")); err != nil {
			continue // not a template folder
		}
		ex := Example{Name: dir.Name(), Files: map[string]string{}, SKUs: []exampleSKU{}}
		if err := readCatalogFile(fsys, &ex, path.Join(dir.Name(), "template.yaml"), &ex.Template); err != nil {
			return nil, err
		}
		ex.DisplayName, ex.Description = ex.Template.Metadata.DisplayName, ex.Template.Metadata.Description
		skuFiles := itemFiles(fsys, dir.Name())
		sort.Strings(skuFiles)
		for _, f := range skuFiles {
			var sku exampleSKU
			if err := readCatalogFile(fsys, &ex, f, &sku); err != nil {
				return nil, err
			}
			ex.SKUs = append(ex.SKUs, sku)
		}
		list = append(list, ex)
	}
	return list, nil
}

func readCatalogFile(fsys fs.FS, ex *Example, name string, into any) error {
	data, err := fs.ReadFile(fsys, name)
	if err != nil {
		return err
	}
	ex.Files[path.Base(name)] = string(data)
	if err := yaml.Unmarshal(data, into); err != nil {
		return fmt.Errorf("%s: %w", name, err)
	}
	return nil
}

// SyncResult says what a Git sync changed.
type SyncResult struct {
	Commit    string   `json:"commit"`
	Created   []string `json:"created"`
	Updated   []string `json:"updated"`
	Unchanged []string `json:"unchanged"`
	NotInGit  []string `json:"notInGit"` // templates/SKUs created by an earlier sync that are gone from Git
	Errors    []string `json:"errors"`
}

// ApplyFromGit creates or updates templates and SKUs. ctx must carry an admin
// subject whose UserID is the gitops system user (creator of synced items).
func (s *Service) ApplyFromGit(ctx context.Context, list []Example) (SyncResult, error) {
	res := SyncResult{Created: []string{}, Updated: []string{}, Unchanged: []string{}, NotInGit: []string{}, Errors: []string{}}
	syncUser := SubjectFrom(ctx).UserID
	templates, err := s.store.ListTemplates(ctx)
	if err != nil {
		return res, err
	}
	skus, err := s.store.ListSKUs(ctx, false)
	if err != nil {
		return res, err
	}
	tplByName := map[string]store.Template{}
	for _, t := range templates {
		tplByName[t.Name] = t
	}
	skuByName := map[string]store.SKU{}
	for _, k := range skus {
		skuByName[k.Name] = k
	}
	seen := map[string]bool{}

	for _, ex := range list {
		name := ex.Template.Metadata.Name
		if name == "" {
			name = ex.Name
		}
		seen["template/"+name] = true
		tplID, version, change, err := s.syncTemplate(ctx, tplByName, name, ex)
		if err != nil {
			res.Errors = append(res.Errors, "template "+name+": "+err.Error())
			continue
		}
		addResult(&res, "template/"+name, change)

		for _, sku := range ex.SKUs {
			skuName := sku.Metadata.Name
			seen["sku/"+skuName] = true
			in := SKUInput{Name: skuName, DisplayName: sku.Metadata.DisplayName, Description: sku.Metadata.Description,
				TemplateID: tplID, TemplateVersion: version, Form: sku.Spec.Form, Settings: sku.Spec.SKUSettings}
			change, err := s.syncSKU(ctx, skuByName, in)
			if err != nil {
				res.Errors = append(res.Errors, "sku "+skuName+": "+err.Error())
				continue
			}
			addResult(&res, "sku/"+skuName, change)
		}
	}
	for _, t := range templates {
		if t.CreatedBy == syncUser && !seen["template/"+t.Name] {
			res.NotInGit = append(res.NotInGit, "template/"+t.Name)
		}
	}
	for _, k := range skus {
		if k.CreatedBy == syncUser && !seen["sku/"+k.Name] {
			res.NotInGit = append(res.NotInGit, "sku/"+k.Name)
		}
	}
	return res, nil
}

func addResult(res *SyncResult, name, change string) {
	switch change {
	case "created":
		res.Created = append(res.Created, name)
	case "updated":
		res.Updated = append(res.Updated, name)
	default:
		res.Unchanged = append(res.Unchanged, name)
	}
}

// syncTemplate returns the template id, its newest published version and what happened.
func (s *Service) syncTemplate(ctx context.Context, existing map[string]store.Template, name string, ex Example) (string, int, string, error) {
	in := TemplateInput{Name: name, DisplayName: ex.Template.Metadata.DisplayName, Description: ex.Template.Metadata.Description,
		Tags: ex.Template.Metadata.Tags, Spec: ex.Template.Spec}
	t, ok := existing[name]
	if !ok {
		created, err := s.CreateTemplate(ctx, in)
		if err != nil {
			return "", 0, "", err
		}
		d, err := s.PublishTemplate(ctx, created.ID)
		if err != nil {
			return "", 0, "", err
		}
		return created.ID, newestPublished(d.Versions), "created", nil
	}
	versions, err := s.store.ListTemplateVersions(ctx, t.ID)
	if err != nil {
		return "", 0, "", err
	}
	want, _ := json.Marshal(in.Spec)
	current := newestPublished(versions)
	for _, v := range versions {
		if v.Version == current && sameJSON(v.Spec, want) && t.DisplayName == in.DisplayName && t.Description == in.Description {
			return t.ID, current, "unchanged", nil
		}
	}
	if _, err := s.SaveTemplate(ctx, t.ID, in); err != nil {
		return "", 0, "", err
	}
	d, err := s.PublishTemplate(ctx, t.ID)
	if err != nil {
		return "", 0, "", err
	}
	return t.ID, newestPublished(d.Versions), "updated", nil
}

func (s *Service) syncSKU(ctx context.Context, existing map[string]store.SKU, in SKUInput) (string, error) {
	k, ok := existing[in.Name]
	if !ok {
		created, err := s.CreateSKU(ctx, in)
		if err != nil {
			return "", err
		}
		_, err = s.PublishSKU(ctx, created.ID, true)
		return "created", err
	}
	row, err := s.skuRow(ctx, in)
	if err != nil {
		return "", err
	}
	if k.TemplateID == in.TemplateID && k.TemplateVersion == in.TemplateVersion && sameJSON(k.Form, row.Form) &&
		sameJSON(k.Settings, row.Settings) && k.DisplayName == row.DisplayName && k.Description == row.Description && k.Published {
		return "unchanged", nil
	}
	if _, err := s.SaveSKU(ctx, k.ID, in); err != nil {
		return "", err
	}
	_, err = s.PublishSKU(ctx, k.ID, true)
	return "updated", err
}

func newestPublished(versions []store.TemplateVersion) int {
	newest := 0
	for _, v := range versions {
		if v.PublishedAt != nil && v.Version > newest {
			newest = v.Version
		}
	}
	return newest
}

// sameJSON compares two JSON documents ignoring key order and spacing.
func sameJSON(a, b []byte) bool {
	var x, y any
	if json.Unmarshal(a, &x) != nil || json.Unmarshal(b, &y) != nil {
		return bytes.Equal(a, b)
	}
	ja, _ := json.Marshal(x)
	jb, _ := json.Marshal(y)
	return bytes.Equal(ja, jb)
}

// itemFiles lists a folder's catalog item files (item-*.yaml).
func itemFiles(fsys fs.FS, dir string) []string {
	files, _ := fs.Glob(fsys, path.Join(dir, "item-*.yaml"))
	return files
}
