package template

import (
	"os"
	"path/filepath"
	"reflect"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// fillTemplate sets every field that a template file can hold to a text that
// names the field, and returns these texts.
func fillTemplate(t *testing.T, value reflect.Value, name string) []string {
	t.Helper()
	switch value.Interface().(type) {
	case string:
		value.SetString(name)
	case []string:
		value.Set(reflect.ValueOf([]string{name}))
	case map[string]any:
		value.Set(reflect.ValueOf(map[string]any{"nuclei": []any{name}}))
	case map[string]ProviderConfig: // only the provider name is shown
		value.Set(reflect.ValueOf(map[string]ProviderConfig{name: {Path: "docker-compose.yaml"}}))
	case Vulnerabilities: // TestFindingsAreShown checks them
		return nil
	case *Flag: // shown as the goal of the lab
		value.Set(reflect.ValueOf(&Flag{Location: name + ".location"}))
		return []string{"capture the flag (" + name + ".location)"}
	default:
		require.Equal(t, reflect.Struct, value.Kind(), "%s has a type that this test does not know: show it in Fields and add it here", name)
		var names []string
		for i := range value.NumField() {
			if key := value.Type().Field(i).Tag.Get("yaml"); key != "-" {
				names = append(names, fillTemplate(t, value.Field(i), name+"."+key)...)
			}
		}
		return names
	}
	return []string{name}
}

// TestEveryFieldIsShown fails when a field is added to the model but not to
// Fields, which "vt inspect" and the details of the full-screen view show.
func TestEveryFieldIsShown(t *testing.T) {
	var template Template
	names := fillTemplate(t, reflect.ValueOf(&template).Elem(), "template")

	var shown []string
	for _, field := range template.Fields() {
		shown = append(shown, field[1])
	}
	for _, name := range names {
		found := false
		for _, value := range shown {
			found = found || value == name || value == "nuclei: "+name
		}
		assert.True(t, found, "%s is not in Fields", name)
	}
}

// TestFieldTypesThatHideATemplate records which mistakes in a template file
// remove that template from vt. The other templates always stay.
func TestFieldTypesThatHideATemplate(t *testing.T) {
	const good = `info: {name: n, author: a, type: Lab, targets: [t], tags: [t]}
providers: {docker-compose: {path: docker-compose.yaml}}
`
	for name, test := range map[string]struct {
		content string
		loads   bool
	}{
		"list of findings":     {good + "vulnerabilities: [{id: 1, param: q, request: GET /}]\n", true},
		"one finding, no list": {good + "vulnerabilities: {method: GET, endpoint: /, param: q}\n", true},
		"findings as text":     {good + "vulnerabilities: text\n", true},
		"finding as text":      {good + "vulnerabilities: [text]\n", true},
		"unknown field":        {good + "technical: text\n", true},
		"poc with steps":       {good + "poc: {manual: {steps: [a]}}\n", true},
		"number as text":       {good + "remediation: [1]\n", true},
		"text as list":         {good + "remediation: text\n", false},
		"list as map":          {good + "poc: [a.yaml]\n", false},
		"control character":    {good + "technical: \"a\\ab\"\n", false},
		"CRLF in a request":    {good + "vulnerabilities: [{request: \"GET /\\r\\n\"}]\n", false},
	} {
		t.Run(name, func(t *testing.T) {
			repo := t.TempDir()
			for id, content := range map[string]string{"vt-good": good, "vt-probe": test.content} {
				dir := filepath.Join(repo, "labs", id)
				require.NoError(t, os.MkdirAll(dir, 0o750))
				require.NoError(t, os.WriteFile(filepath.Join(dir, "index.yaml"), []byte("id: "+id+"\n"+content), 0o600))
			}
			templates, _, err := LoadRepo(t.Context(), repo)
			require.NoError(t, err)
			assert.Contains(t, templates, "vt-good")
			_, loaded := templates["vt-probe"]
			assert.Equal(t, test.loads, loaded)
		})
	}
}
