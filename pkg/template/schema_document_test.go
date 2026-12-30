package template

import (
	"bytes"
	"cmp"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/santhosh-tekuri/jsonschema/v6"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	yaml "gopkg.in/yaml.v3"
)

// compileSchema returns the schema that "vt template --schema" prints, ready
// to check a document.
func compileSchema(t *testing.T) *jsonschema.Schema {
	t.Helper()
	data, err := Schema()
	require.NoError(t, err)
	document, err := jsonschema.UnmarshalJSON(bytes.NewReader(data))
	require.NoError(t, err)
	compiler := jsonschema.NewCompiler()
	require.NoError(t, compiler.AddResource("template.json", document))
	schema, err := compiler.Compile("template.json")
	require.NoError(t, err)
	return schema
}

// checkDocument applies the schema to the text of an index.yaml file, as an
// editor does. The error is nil when the schema accepts the file.
func checkDocument(t *testing.T, schema *jsonschema.Schema, content string) error {
	t.Helper()
	var document any
	require.NoError(t, yaml.Unmarshal([]byte(content), &document))
	// The schema library reads the values of encoding/json.
	data, err := json.Marshal(document)
	require.NoError(t, err)
	value, err := jsonschema.UnmarshalJSON(bytes.NewReader(data))
	require.NoError(t, err)
	return schema.Validate(value)
}

// loadsInVT reports whether LoadRepo keeps a template with this content. The
// directory has the name of the id that the test names, as the loader requires.
func loadsInVT(t *testing.T, dirName, content string) bool {
	t.Helper()
	repo := t.TempDir()
	for name, text := range map[string]string{"vt-good": minimalDocument("vt-good"), dirName: content} {
		dir := filepath.Join(repo, "labs", name)
		require.NoError(t, os.MkdirAll(dir, 0o750))
		require.NoError(t, os.WriteFile(filepath.Join(dir, "index.yaml"), []byte(text), 0o600))
	}
	templates, _, err := LoadRepo(t.Context(), repo)
	require.NoError(t, err)
	require.Contains(t, templates, "vt-good", "a bad template must not hide a good one")
	for _, loaded := range templates {
		if filepath.Base(loaded.Dir) == dirName {
			return true
		}
	}
	return false
}

// minimalDocument is the smallest index.yaml that vt loads: only the required
// fields.
func minimalDocument(id string) string {
	return "id: " + id + `
info:
  name: n
  author: a
  type: Lab
  targets: [t]
  tags: [g]
providers:
  docker-compose:
    path: docker-compose.yaml
`
}

// TestSchemaAndLoaderAgree applies the schema to real documents and loads the
// same documents with LoadRepo. For these documents the two give the same
// answer: an author who sees no error in the editor has a template that vt
// loads, and an error in the editor is an error in vt.
func TestSchemaAndLoaderAgree(t *testing.T) {
	const id = "vt-probe"
	valid := minimalDocument(id)
	without := func(line string) string {
		require.Contains(t, valid, line)
		return strings.Replace(valid, line, "", 1)
	}
	with := func(old, replacement string) string {
		require.Contains(t, valid, old)
		return strings.Replace(valid, old, replacement, 1)
	}
	schema := compileSchema(t)

	for name, test := range map[string]struct {
		content  string
		accepted bool
	}{
		"only the required fields": {valid, true},
		"unknown field":            {valid + "technical: text\n", true},
		"unknown provider name":    {with("docker-compose:", "podman:"), true},
		"score as text":            {with("  tags: [g]\n", "  tags: [g]\n  cvss: {score: \"9.1\"}\n"), true},
		"score as a number":        {with("  tags: [g]\n", "  tags: [g]\n  cvss: {score: 9.1}\n"), true},
		"a full finding": {valid + "vulnerabilities:\n" +
			"  - {id: f1, name: SQL injection, cwe: CWE-89, method: POST, endpoint: /login," +
			" param: username, location: body, auth_required: false, vulnerable: true, chain: [Log in]}\n", true},

		"a flag": {valid + "flag: {location: /flag}\n", true},

		"no id":                  {without("id: " + id + "\n"), false},
		"no info":                {"id: " + id + "\nproviders: {docker-compose: {path: docker-compose.yaml}}\n", false},
		"no providers":           {valid[:strings.Index(valid, "providers:")], false},
		"no name":                {without("  name: n\n"), false},
		"no author":              {without("  author: a\n"), false},
		"no type":                {without("  type: Lab\n"), false},
		"no targets":             {without("  targets: [t]\n"), false},
		"no tags":                {without("  tags: [g]\n"), false},
		"no path":                {with("path: docker-compose.yaml", "file: docker-compose.yaml"), false},
		"empty name":             {with("name: n", `name: ""`), false},
		"empty author":           {with("author: a", `author: ""`), false},
		"empty type":             {with("type: Lab", `type: ""`), false},
		"empty targets":          {with("targets: [t]", "targets: []"), false},
		"empty tags":             {with("tags: [g]", "tags: []"), false},
		"id without vt-":         {with("id: "+id, "id: probe"), false},
		"id with a capital":      {with("id: "+id, "id: vt-Probe"), false},
		"id with a dash first":   {with("id: "+id, "id: vt--probe"), false},
		"providers has no value": {valid[:strings.Index(valid, "  docker-compose:")], false},
		"path is not YAML":       {with("docker-compose.yaml", "run.sh"), false},
		"tags as text":           {with("tags: [g]", "tags: g"), false},
		"flag without location":  {valid + "flag: {}\n", false},
		"empty flag location":    {valid + "flag: {location: \"\"}\n", false},
		"remediation as text":    {valid + "remediation: text\n", false},
		"poc as a list":          {valid + "poc: [a.yaml]\n", false},
		"provider as text":       {with("\n    path: docker-compose.yaml", " docker-compose.yaml"), false},
		"info as a list":         {"id: " + id + "\ninfo: [n]\nproviders: {docker-compose: {path: docker-compose.yaml}}\n", false},
		"affected version text":  {with("  tags: [g]\n", "  tags: [g]\n  affected_versions: 1.0\n"), false},
	} {
		t.Run(name, func(t *testing.T) {
			// The directory has the name of the id, so that only the id rule answers.
			var document struct{ ID string }
			require.NoError(t, yaml.Unmarshal([]byte(test.content), &document))
			dirName := cmp.Or(document.ID, id)
			err := checkDocument(t, schema, test.content)
			if test.accepted {
				assert.NoError(t, err, "schema")
			} else {
				assert.Error(t, err, "schema")
			}
			assert.Equal(t, test.accepted, loadsInVT(t, dirName, test.content), "LoadRepo")
		})
	}
}

// TestSchemaAndLoaderDiffer records the documents for which the schema and vt
// give different answers today. Each line is a known difference, not a wish:
// when a change removes one, move the line to TestSchemaAndLoaderAgree.
//
// The loader is the stricter one for provider paths, because Validate checks
// more than a schema can say. The schema is the stricter one for types,
// because the YAML decoder turns a number into text and the findings never
// stop a lab.
func TestSchemaAndLoaderDiffer(t *testing.T) {
	const id = "vt-probe"
	valid := minimalDocument(id)
	with := func(old, replacement string) string {
		require.Contains(t, valid, old)
		return strings.Replace(valid, old, replacement, 1)
	}
	schema := compileSchema(t)

	for name, test := range map[string]struct {
		content string
		// rejectedAt is the field that the schema rejects. When it is empty,
		// the schema accepts the document and vt does not load it.
		rejectedAt string
		dirName    string
	}{
		// The schema rejects, vt loads.
		"name as a number":           {content: with("name: n", "name: 1"), rejectedAt: "/info/name"},
		"remediation as numbers":     {content: valid + "remediation: [1]\n", rejectedAt: "/remediation/0"},
		"one finding, no list":       {content: valid + "vulnerabilities: {id: f1, name: n, auth_required: false}\n", rejectedAt: "/vulnerabilities"},
		"findings as text":           {content: valid + "vulnerabilities: text\n", rejectedAt: "/vulnerabilities"},
		"finding without an id":      {content: valid + "vulnerabilities: [{name: n, auth_required: false}]\n", rejectedAt: "/vulnerabilities/0"},
		"finding without login flag": {content: valid + "vulnerabilities: [{id: f1, name: n}]\n", rejectedAt: "/vulnerabilities/0"},
		"chain as text":              {content: valid + "vulnerabilities: [{id: f1, name: n, auth_required: false, chain: a}]\n", rejectedAt: "/vulnerabilities/0/chain"},
		"empty step in a chain":      {content: valid + "vulnerabilities: [{id: f1, name: n, auth_required: false, chain: ['']}]\n", rejectedAt: "/vulnerabilities/0/chain/0"},
		"unknown finding location":   {content: valid + "vulnerabilities: [{id: f1, name: n, auth_required: false, location: form}]\n", rejectedAt: "/vulnerabilities/0/location"},

		// The schema accepts, vt does not load.
		"empty provider map":       {content: valid[:strings.Index(valid, "providers:")] + "providers: {}\n"},
		"path that leaves the lab": {content: with("path: docker-compose.yaml", "path: ../other/docker-compose.yaml")},
		"absolute path":            {content: with("path: docker-compose.yaml", "path: /etc/docker-compose.yaml")},
		"two dots in a file name":  {content: with("path: docker-compose.yaml", "path: a..b.yaml")},
		"id is not the directory":  {content: valid, dirName: "vt-other"},
		"control character":        {content: valid + "technical: \"a\\ab\"\n"},
	} {
		t.Run(name, func(t *testing.T) {
			err := checkDocument(t, schema, test.content)
			if test.rejectedAt == "" {
				assert.NoError(t, err, "schema")
			} else if assert.Error(t, err, "schema") {
				assert.Contains(t, err.Error(), "'"+test.rejectedAt+"'", "the schema names the field")
			}
			loaded := loadsInVT(t, cmp.Or(test.dirName, id), test.content)
			assert.Equal(t, test.rejectedAt != "", loaded, "LoadRepo")
		})
	}
}

// TestCorpusAgainstSchema applies the schema to each real template and logs
// what the schema rejects.
func TestCorpusAgainstSchema(t *testing.T) {
	repo, files := corpusFiles(t)
	schema := compileSchema(t)

	rejected := 0
	for _, file := range files {
		content, err := os.ReadFile(file) //nolint:gosec // a path below the directory that the developer names
		require.NoError(t, err)
		if err := checkDocument(t, schema, string(content)); err != nil {
			rejected++
			t.Logf("%s: %v", strings.TrimPrefix(file, repo), err)
		}
	}
	t.Logf("the schema rejects %d of %d templates", rejected, len(files))
}
