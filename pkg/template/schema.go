package template

import (
	"encoding/json"

	"github.com/invopop/jsonschema"
)

// Schema returns the JSON Schema of a template file (index.yaml), for editors
// and for checks outside vt.
//
// The schema is made from the Template type, and it requires what Validate
// requires. It accepts unknown fields, as the loader does. Validate checks
// more than a schema can say, for example that a provider path stays inside
// the template directory.
func Schema() ([]byte, error) {
	reflector := jsonschema.Reflector{
		FieldNameTag:               "yaml",
		RequiredFromJSONSchemaTags: true,
		AllowAdditionalProperties:  true,
		ExpandedStruct:             true,
	}
	schema := reflector.Reflect(&Template{})
	schema.Title = "vt template"
	schema.Description = "A vulnerable target that vt can start (index.yaml)."
	if id, ok := schema.Properties.Get("id"); ok {
		id.Pattern = templateIDRegex.String()
	}
	if provider, ok := schema.Definitions["ProviderConfig"]; ok {
		if path, ok := provider.Properties.Get("path"); ok {
			path.Pattern = providerPathPattern
		}
	}
	// The templates write the score as 9.8 and as "9.8", and the loader reads both.
	if cvss, ok := schema.Definitions["Cvss"]; ok {
		if score, ok := cvss.Properties.Get("score"); ok {
			score.Type = ""
			score.AnyOf = []*jsonschema.Schema{{Type: "string"}, {Type: "number"}}
		}
	}
	return json.MarshalIndent(schema, "", "  ")
}
