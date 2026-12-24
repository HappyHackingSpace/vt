# Template schema

This page tells you which rules a template file (`index.yaml`) must follow, which code enforces each rule, and which test proves it.

The field list for template authors is in the [wiki](https://github.com/HappyHackingSpace/vt/wiki/Template-Structure).

## Three layers

| Layer | Where | What it does |
|---|---|---|
| Type | `Template` in `pkg/template/template.go` | Names the fields and their YAML keys. |
| Loader | `LoadRepo` and `Validate` in `pkg/template` | Decides whether `vt` shows and starts a template. |
| Schema | `Schema()` in `pkg/template/schema.go` | Makes a JSON Schema from the type. Editors and CI use it. |

The loader is the authority. A template that the loader rejects does not exist for `vt`.
The schema is a help for authors. Print it with this command:

```sh
vt template --schema > index.schema.json
```

## Rules that the loader and the schema share

For these rules, the schema and the loader give the same answer.
`TestSchemaAndLoaderAgree` applies the schema to a document and loads the same document with `LoadRepo`.

| Rule | Code | Test case |
|---|---|---|
| `id`, `info` and `providers` are required. | `Template.Validate` | `no id`, `no info`, `no providers` |
| `id` matches `^vt-[a-z0-9][a-z0-9_-]*$`. | `templateIDRegex` | `id without vt-`, `id with a capital`, `id with a dash first` |
| `info.name`, `info.author` and `info.type` are required and not empty. | `Info.Validate` | `no name`, `empty name`, and the same for the other fields |
| `info.targets` and `info.tags` are required and have one item or more. | `Info.Validate` | `no targets`, `empty targets`, `no tags`, `empty tags` |
| Each provider has a `path` that ends with `.yaml` or `.yml`. | `ProviderConfig.Validate` | `no path`, `path is not YAML` |
| A `flag`, when the template has one, has a `location` that is not empty. | `Template.Validate` | `a flag`, `flag without location`, `empty flag location` |
| A list field holds a list, and a map field holds a map. | YAML decoder | `tags as text`, `remediation as text`, `poc as a list` |
| Unknown fields are accepted. | `Schema()`, YAML decoder | `unknown field` |

`TestSchemaRequiresWhatValidateRequires` also compares the required lists of the schema with `Validate`.

## Rules that only the loader enforces

A schema cannot say these rules. The schema accepts the document, and `vt` does not load the template.
`TestSchemaAndLoaderDiffer` records each one.

| Rule | Code | Test case |
|---|---|---|
| `id` is the name of the directory of the template. | `loadTemplatesFromCategory` | `id is not the directory` |
| A provider path is relative and does not contain `..`. | `ProviderConfig.Validate` | `path that leaves the lab`, `absolute path`, `two dots in a file name` |
| No text holds a control character. | `readYAML` | `control character` |
| `providers` has one provider or more. | `Template.Validate` | `empty provider map` |
| Two templates do not share an `id`. The loader keeps the first one. | `LoadRepo` | `TestLoadRepo_DuplicateIDKeepsFirst` |
| The Compose file exists and is not a link that leaves the directory. `vt start` checks this, not the loader. | `Template.DockerComposePath` | `TestDockerComposePathErrors` |

## Where the schema is stricter than the loader

The schema rejects these documents, and `vt` loads them.
`TestSchemaAndLoaderDiffer` records each one.

| Document | Why `vt` loads it | Test case |
|---|---|---|
| `cvss.score: 9.1` without quotes | The YAML decoder reads a number into a text field. | `score as a number` |
| A number in a text field, for example `name: 1` | The same. | `name as a number`, `remediation as numbers` |
| One finding that is not in a list | Older templates have this form. | `one finding, no list` |
| A finding without `id`, `name` or `auth_required`, or with an unknown `location` or a wrong `chain` | The findings only describe the lab. A mistake in them never stops the lab. | `finding without an id`, `finding without login flag`, `unknown finding location`, `chain as text`, `empty step in a chain` |

The first line is important for authors: many templates write the score without quotes.
Until the schema accepts a number, an editor that uses the schema shows an error for these templates.

## Run the tests

Run the template tests:

```sh
go test ./pkg/template/
```

Run the tests on the real templates. Set `VT_TEMPLATES_DIR` to a checkout of [vt-templates](https://github.com/HappyHackingSpace/vt-templates):

```sh
VT_TEMPLATES_DIR=~/vt-templates go test -run Corpus -v ./pkg/template/
```

`TestCorpusLoads` fails when `vt` does not load a template or does not find its Compose file.
`TestCorpusAgainstSchema` prints each template that the schema rejects. It does not fail, because the differences above are known.
If `VT_TEMPLATES_DIR` is empty, the two tests do not run.

## Change a rule

1. Change the `Template` type or `Validate`.
2. Move the test case to the table that is now correct: `TestSchemaAndLoaderAgree` or `TestSchemaAndLoaderDiffer`.
3. Update the tables on this page.
4. Run the tests on the real templates.
