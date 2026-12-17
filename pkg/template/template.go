package template

import (
	"fmt"
	"maps"
	"slices"
	"strings"

	"github.com/happyhackingspace/vt/internal/ui"
)

// Template represents a vulnerable target environment configuration.
type Template struct {
	ID             string                    `yaml:"id" jsonschema:"required"`
	Info           Info                      `yaml:"info" jsonschema:"required"`
	ProofOfConcept map[string]any            `yaml:"poc"`
	Remediation    []string                  `yaml:"remediation"`
	Providers      map[string]ProviderConfig `yaml:"providers" jsonschema:"required,minProperties=1"`
	PostInstall    []string                  `yaml:"post-install"`
	// Dir is the directory that the template was loaded from. It is empty for a
	// template that did not come from LoadRepo.
	Dir string `yaml:"-"`
}

// Info contains metadata about a template.
type Info struct {
	Name             string   `yaml:"name" jsonschema:"required,minLength=1"`
	Description      string   `yaml:"description"`
	Author           string   `yaml:"author" jsonschema:"required,minLength=1"`
	Targets          []string `yaml:"targets" jsonschema:"required,minItems=1"`
	Type             string   `yaml:"type" jsonschema:"required,minLength=1"`
	AffectedVersions []string `yaml:"affected_versions"`
	FixedVersion     string   `yaml:"fixed_version"`
	Cve              string   `yaml:"cve"`
	Cwe              string   `yaml:"cwe"`
	Cvss             Cvss     `yaml:"cvss"`
	Difficulty       string   `yaml:"difficulty"`
	Tags             []string `yaml:"tags" jsonschema:"required,minItems=1"`
	References       []string `yaml:"references"`
}

// ProviderConfig contains configuration for a specific provider.
type ProviderConfig struct {
	Path string `yaml:"path" jsonschema:"required"`
}

// Cvss represents Common Vulnerability Scoring System information.
type Cvss struct {
	Score    string `yaml:"score"`
	Severity string `yaml:"severity"`
	Metrics  string `yaml:"metrics"`
}

// String returns the fields of the template that have a value, one on a line.
func (t Template) String() string {
	return ui.Details(ui.Style{}, t.Fields()...)
}

// Fields returns the details of the template as name and value pairs, in the
// order that "vt inspect" shows them. The value of a field that the template
// does not set is empty.
func (t Template) Fields() [][2]string {
	return [][2]string{
		{"ID", t.ID},
		{"Name", t.Info.Name},
		{"Description", t.Info.Description},
		{"Author", t.Info.Author},
		{"Type", t.Info.Type},
		{"Difficulty", t.Info.Difficulty},
		{"Targets", formatList(t.Info.Targets)},
		{"Affected Versions", formatList(t.Info.AffectedVersions)},
		{"Fixed Version", t.Info.FixedVersion},
		{"CVE", t.Info.Cve},
		{"CWE", t.Info.Cwe},
		{"Severity", t.Info.Cvss.Severity},
		{"CVSS Score", t.Info.Cvss.Score},
		{"CVSS Metrics", t.Info.Cvss.Metrics},
		{"Tags", strings.Join(t.Info.Tags, ", ")},
		{"References", formatList(t.Info.References)},
		{"Proof of Concept", formatPoc(t.ProofOfConcept)},
		{"Remediation", formatList(t.Remediation)},
		{"Providers", formatProviders(t.Providers)},
		{"Post Install", formatList(t.PostInstall)},
	}
}

// GetByID retrieves a template by its ID from the given templates map.
func GetByID(templates map[string]Template, templateID string) (*Template, error) {
	tmpl, ok := templates[templateID]
	if !ok || tmpl.ID == "" {
		return nil, fmt.Errorf("template %s not found", templateID)
	}
	return &tmpl, nil
}

func formatPoc(poc map[string]any) string {
	if len(poc) == 0 {
		return ""
	}
	var parts []string
	for _, key := range slices.Sorted(maps.Keys(poc)) {
		parts = append(parts, fmt.Sprintf("%s: %s", key, formatPocValue(poc[key])))
	}
	return strings.Join(parts, "\n")
}

func formatPocValue(v any) string {
	switch val := v.(type) {
	case []any:
		strs := make([]string, 0, len(val))
		for _, item := range val {
			strs = append(strs, fmt.Sprintf("%v", item))
		}
		return strings.Join(strs, ", ")
	case []string:
		return strings.Join(val, ", ")
	case map[string]any:
		var nested []string
		for _, k := range slices.Sorted(maps.Keys(val)) {
			nested = append(nested, fmt.Sprintf("%s=%v", k, val[k]))
		}
		return "{" + strings.Join(nested, ", ") + "}"
	default:
		return fmt.Sprintf("%v", val)
	}
}

func formatProviders(providers map[string]ProviderConfig) string {
	return strings.Join(slices.Sorted(maps.Keys(providers)), "\n")
}

func formatList(items []string) string {
	return strings.Join(items, "\n")
}
