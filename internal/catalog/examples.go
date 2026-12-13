package catalog

import (
	"context"
	"fmt"
	"io/fs"
	"path"
	"sort"

	"sigs.k8s.io/yaml"

	"kubebound/examples"
	"kubebound/internal/template"
)

// Example is one shipped example (admins only).
type Example struct {
	Name        string            `json:"name"`
	DisplayName string            `json:"displayName"`
	Description string            `json:"description"`
	Template    exampleTemplate   `json:"template"`
	SKUs        []exampleSKU      `json:"catalogItems"`
	Files       map[string]string `json:"files"` // file name → YAML text, for reading in the UI
}

type metadata struct {
	Name        string   `json:"name"`
	DisplayName string   `json:"displayName"`
	Description string   `json:"description"`
	Tags        []string `json:"tags"`
}

type exampleTemplate struct {
	Metadata metadata          `json:"metadata"`
	Spec     template.Template `json:"spec"`
}

type exampleSKU struct {
	Metadata metadata `json:"metadata"`
	Spec     struct {
		SKUSettings
		Form template.Form `json:"form"`
	} `json:"spec"`
}

// ListExamples returns the shipped examples.
func (s *Service) ListExamples(ctx context.Context) ([]Example, error) {
	if !SubjectFrom(ctx).Admin {
		return nil, ErrForbidden
	}
	return loadExamples()
}

// CloneExample creates a published template version and unpublished SKUs
// from an example. prefix names the new template; SKUs get "<prefix>-<sku>".
func (s *Service) CloneExample(ctx context.Context, name, prefix string) (string, error) {
	if !SubjectFrom(ctx).Admin {
		return "", ErrForbidden
	}
	list, err := loadExamples()
	if err != nil {
		return "", err
	}
	for _, ex := range list {
		if ex.Name != name {
			continue
		}
		t, err := s.CreateTemplate(ctx, TemplateInput{
			Name: prefix, DisplayName: ex.Template.Metadata.DisplayName,
			Description: ex.Template.Metadata.Description, Tags: ex.Template.Metadata.Tags, Spec: ex.Template.Spec,
		})
		if err != nil {
			return "", err
		}
		if _, err := s.PublishTemplate(ctx, t.ID); err != nil {
			return "", err
		}
		for _, sku := range ex.SKUs {
			_, err := s.CreateSKU(ctx, SKUInput{
				Name: prefix + "-" + sku.Metadata.Name, DisplayName: sku.Metadata.DisplayName,
				Description: sku.Metadata.Description, TemplateID: t.ID, TemplateVersion: 1,
				Form: sku.Spec.Form, Settings: sku.Spec.SKUSettings,
			})
			if err != nil {
				return "", err
			}
		}
		s.audit(ctx, "example.clone", "template/"+prefix, "ok", "from example "+name)
		return t.ID, nil
	}
	return "", invalid("unknown example %q", name)
}

func loadExamples() ([]Example, error) {
	dirs, err := fs.ReadDir(examples.Files, ".")
	if err != nil {
		return nil, err
	}
	list := []Example{}
	for _, dir := range dirs {
		if !dir.IsDir() {
			continue
		}
		ex := Example{Name: dir.Name(), Files: map[string]string{}, SKUs: []exampleSKU{}}
		if err := readExampleFile(&ex, path.Join(dir.Name(), "template.yaml"), &ex.Template); err != nil {
			return nil, err
		}
		ex.DisplayName = ex.Template.Metadata.DisplayName
		ex.Description = ex.Template.Metadata.Description

		skuFiles := itemFiles(examples.Files, dir.Name())
		sort.Strings(skuFiles)
		for _, f := range skuFiles {
			var sku exampleSKU
			if err := readExampleFile(&ex, f, &sku); err != nil {
				return nil, err
			}
			ex.SKUs = append(ex.SKUs, sku)
		}
		list = append(list, ex)
	}
	return list, nil
}

func readExampleFile(ex *Example, name string, into any) error {
	data, err := fs.ReadFile(examples.Files, name)
	if err != nil {
		return err
	}
	ex.Files[path.Base(name)] = string(data)
	if err := yaml.Unmarshal(data, into); err != nil {
		return fmt.Errorf("example %s: %w", name, err)
	}
	return nil
}
