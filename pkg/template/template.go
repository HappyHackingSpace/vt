package template

import (
	"fmt"
	"maps"
	"regexp"
	"slices"
	"strings"

	"github.com/happyhackingspace/vt/internal/ui"
)

// listItem matches a line such as "- text" or "2. text".
var listItem = regexp.MustCompile(`^([-*•]|\d+[.)])\s`)

// Template represents a vulnerable target environment configuration.
type Template struct {
	ID              string                    `yaml:"id" jsonschema:"required"`
	Info            Info                      `yaml:"info" jsonschema:"required"`
	Vulnerabilities Vulnerabilities           `yaml:"vulnerabilities"`
	ProofOfConcept  map[string]any            `yaml:"poc"`
	Remediation     []string                  `yaml:"remediation"`
	Providers       map[string]ProviderConfig `yaml:"providers" jsonschema:"required,minProperties=1"`
	PostInstall     []string                  `yaml:"post-install"`
	// Flag is set when the lab hides a flag for the learner to find.
	Flag *Flag `yaml:"flag"`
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
	// Cwe is the CWE of a template from before each finding had its own.
	//
	// Deprecated: use the Cwe of Template.Vulnerabilities.
	Cwe        string   `yaml:"cwe"`
	Cvss       Cvss     `yaml:"cvss"`
	Difficulty string   `yaml:"difficulty"`
	Tags       []string `yaml:"tags" jsonschema:"required,minItems=1"`
	References []string `yaml:"references"`
}

// Flag tells the learner that the lab hides a flag. vt gives every lab its flag
// as FLAG, and "vt submit" checks a flag only for a lab that has this field.
type Flag struct {
	// Location is a hint where the flag is: a path in the lab, "env", "database" or "source".
	Location string `yaml:"location" jsonschema:"required,minLength=1"`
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
	cwes := t.Vulnerabilities.cwes()
	if len(cwes) == 0 && t.Info.Cwe != "" { //nolint:staticcheck // older templates have it here
		cwes = []string{t.Info.Cwe} //nolint:staticcheck // older templates have it here
	}
	return [][2]string{
		{"ID", t.ID},
		{"Name", t.Info.Name},
		{"Description", joinProse(t.Info.Description)},
		{"Author", t.Info.Author},
		{"Type", t.Info.Type},
		{"Difficulty", t.Info.Difficulty},
		{"Goal", t.goal()},
		{"Targets", formatList(t.Info.Targets)},
		{"Affected Versions", formatList(t.Info.AffectedVersions)},
		{"Fixed Version", t.Info.FixedVersion},
		{"CVE", t.Info.Cve},
		{"CWE", strings.Join(cwes, ", ")},
		{"Severity", t.Info.Cvss.Severity},
		{"CVSS Score", t.Info.Cvss.Score},
		{"CVSS Metrics", t.Info.Cvss.Metrics},
		{"Tags", strings.Join(t.Info.Tags, ", ")},
		{"References", formatList(t.Info.References)},
		{"Vulnerabilities", formatList(t.Vulnerabilities.lines())},
		{"Proof of Concept", formatPoc(t.ProofOfConcept)},
		{"Remediation", formatList(t.Remediation)},
		{"Providers", formatProviders(t.Providers)},
		{"Post Install", formatList(t.PostInstall)},
	}
}

// goal is the task of a lab that hides a flag, and empty for any other lab.
func (t Template) goal() string {
	if t.Flag == nil {
		return ""
	}
	return "capture the flag (" + t.Flag.Location + ")"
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

// joinProse joins the lines of each paragraph, so that the text fills the width
// of the terminal and not that of the file. A list item stays on its own line.
func joinProse(s string) string {
	var out strings.Builder
	previous := ""
	for i, line := range strings.Split(strings.TrimSpace(s), "\n") {
		line = strings.TrimSpace(line)
		switch {
		case i == 0:
		case line == "" || previous == "" || listItem.MatchString(line):
			out.WriteString("\n")
		default:
			out.WriteString(" ")
		}
		out.WriteString(line)
		previous = line
	}
	return out.String()
}

func formatList(items []string) string {
	return strings.Join(items, "\n")
}
