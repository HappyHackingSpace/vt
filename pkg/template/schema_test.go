package template

import (
	"encoding/json"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// TestSchemaRequiresWhatValidateRequires keeps the schema and Validate in step:
// a file that the schema accepts must not fail in vt for a missing field.
func TestSchemaRequiresWhatValidateRequires(t *testing.T) {
	data, err := Schema()
	require.NoError(t, err)

	var schema struct {
		Required   []string
		Properties map[string]struct {
			Pattern string
			Ref     string `json:"$ref"`
		}
		Defs map[string]struct {
			Required   []string
			Properties map[string]struct{ Pattern string }
		} `json:"$defs"`
		AdditionalProperties *bool
	}
	require.NoError(t, json.Unmarshal(data, &schema))

	assert.ElementsMatch(t, []string{"id", "info", "providers"}, schema.Required)
	assert.ElementsMatch(t, []string{"name", "author", "targets", "type", "tags"}, schema.Defs["Info"].Required)
	assert.Equal(t, []string{"path"}, schema.Defs["ProviderConfig"].Required)
	assert.Equal(t, []string{"id", "name", "auth_required"}, schema.Defs["Vulnerability"].Required)
	assert.Equal(t, []string{"location"}, schema.Defs["Flag"].Required)
	assert.Equal(t, templateIDRegex.String(), schema.Properties["id"].Pattern)
	assert.Equal(t, providerPathPattern, schema.Defs["ProviderConfig"].Properties["path"].Pattern)
	assert.Contains(t, schema.Properties, "post-install", "field names come from the yaml tags")
	assert.Len(t, schema.Properties, 8, "Template.Dir is not a field of the file")
	assert.Nil(t, schema.AdditionalProperties, "unknown fields are accepted, as the loader accepts them")

	// Each required field is one that Validate rejects when it is missing.
	valid := Template{
		ID:        "vt-x",
		Info:      Info{Name: "n", Author: "a", Targets: []string{"t"}, Type: "Lab", Tags: []string{"g"}},
		Providers: map[string]ProviderConfig{"docker-compose": {Path: "docker-compose.yaml"}},
	}
	require.NoError(t, valid.Validate())
	for name, broken := range map[string]func(*Template){
		"id":        func(t *Template) { t.ID = "" },
		"providers": func(t *Template) { t.Providers = nil },
		"path":      func(t *Template) { t.Providers = map[string]ProviderConfig{"docker-compose": {}} },
		"name":      func(t *Template) { t.Info.Name = "" },
		"author":    func(t *Template) { t.Info.Author = "" },
		"targets":   func(t *Template) { t.Info.Targets = nil },
		"type":      func(t *Template) { t.Info.Type = "" },
		"tags":      func(t *Template) { t.Info.Tags = nil },
		"location":  func(t *Template) { t.Flag = &Flag{} },
	} {
		template := valid
		broken(&template)
		assert.Error(t, template.Validate(), name)
	}
}
