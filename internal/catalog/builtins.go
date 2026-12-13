package catalog

import (
	"context"
	"encoding/json"
	"fmt"
	"slices"

	"kubebound/internal/store"
)

// builtinExamples are the shipped examples every installation gets once as built-in template + catalog item
//: not shared, not editable, not deletable; Clone and Share work as for any item.
func builtinExamples() []string { return []string{"web-app", "postgresql", "redis"} }

const builtinsSetting = "builtins.added"

// SeedBuiltins adds the built-ins not handled before and returns the names it added. A name already used by an
// admin's own template or item is left alone (that example is skipped for good); the setting remembers what was
// handled, so a built-in is never added a second time.
func SeedBuiltins(ctx context.Context, st *store.Store) ([]string, error) {
	handled := []string{}
	if err := st.GetSetting(ctx, builtinsSetting, &handled); err != nil {
		return nil, err
	}
	list, err := loadExamples()
	if err != nil {
		return nil, err
	}
	added := []string{}
	for _, name := range builtinExamples() {
		if slices.Contains(handled, name) {
			continue
		}
		in, err := builtinInput(list, name)
		if err != nil {
			return added, err
		}
		ok, err := st.CreateBuiltin(ctx, in)
		if err != nil {
			return added, fmt.Errorf("built-in %s: %w", name, err)
		}
		if ok {
			added = append(added, name)
		}
		handled = append(handled, name)
		if err := st.PutSetting(ctx, builtinsSetting, handled); err != nil {
			return added, err
		}
	}
	return added, nil
}

func builtinInput(list []Example, name string) (store.BuiltinInput, error) {
	for _, ex := range list {
		if ex.Name != name {
			continue
		}
		if len(ex.SKUs) != 1 {
			return store.BuiltinInput{}, fmt.Errorf("built-in %s: want exactly one catalog item, found %d", name, len(ex.SKUs))
		}
		if err := ex.Template.Spec.Validate(); err != nil {
			return store.BuiltinInput{}, fmt.Errorf("built-in %s: %w", name, err)
		}
		spec, err := json.Marshal(ex.Template.Spec)
		if err != nil {
			return store.BuiltinInput{}, err
		}
		item := ex.SKUs[0]
		form, err := json.Marshal(item.Spec.Form)
		if err != nil {
			return store.BuiltinInput{}, err
		}
		settings, err := json.Marshal(item.Spec.SKUSettings)
		if err != nil {
			return store.BuiltinInput{}, err
		}
		tags, err := cleanTags(ex.Template.Metadata.Tags)
		if err != nil {
			return store.BuiltinInput{}, err
		}
		return store.BuiltinInput{
			Template: ex.Name, DisplayName: ex.Template.Metadata.DisplayName, Description: ex.Template.Metadata.Description,
			Tags: tags, Spec: spec,
			Item: store.SKUInput{Name: item.Metadata.Name, DisplayName: item.Metadata.DisplayName,
				Description: item.Metadata.Description, Form: form, Settings: settings},
		}, nil
	}
	return store.BuiltinInput{}, fmt.Errorf("built-in %s: no such example", name)
}
