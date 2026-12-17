// Package template provides functionality for loading and managing vulnerable target environment templates.
package template

import (
	"bytes"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"unicode"

	"github.com/rs/zerolog/log"
	yaml "gopkg.in/yaml.v3"
)

// loadTemplate loads a template from the specified directory by reading its index.yaml file.
func loadTemplate(dir string) (Template, error) {
	var template Template
	if err := readYAML(dir, "index.yaml", &template); err != nil {
		return template, err
	}
	template.Dir = dir
	return template, template.Validate()
}

// loadPlaybookFromFile parses and validates a single playbook YAML file.
func loadPlaybookFromFile(filePath string) (Playbook, error) {
	var pb Playbook
	if err := readYAML(filepath.Dir(filePath), filepath.Base(filePath), &pb); err != nil {
		return pb, err
	}
	return pb, pb.Validate()
}

// readYAML decodes the file name in dir into out. The file comes from a remote
// repository, so it must not be a link that leaves dir, and no text in it may
// hold a control character: vt prints the text to the terminal.
func readYAML(dir, name string, out any) error {
	root, err := os.OpenRoot(dir)
	if err != nil {
		return err
	}
	defer root.Close() //nolint:errcheck

	data, err := root.ReadFile(name)
	if err != nil {
		return err
	}

	var document yaml.Node
	if err := yaml.Unmarshal(data, &document); err != nil {
		return err
	}
	if line := controlCharacterLine(&document); line > 0 {
		return fmt.Errorf("line %d holds a control character", line)
	}
	if err := document.Decode(out); err != nil {
		return err
	}
	logUnknownFields(filepath.Join(dir, name), data, out)
	return nil
}

// logUnknownFields helps a template author to find a misspelled field, for
// example with "vt inspect --id vt-example -v debug". It is not a warning,
// because most templates have extra fields that vt does not use.
func logUnknownFields(path string, data []byte, out any) {
	if !log.Debug().Enabled() {
		return
	}
	decoder := yaml.NewDecoder(bytes.NewReader(data))
	decoder.KnownFields(true)
	if err := decoder.Decode(reflect.New(reflect.TypeOf(out).Elem()).Interface()); err != nil {
		log.Debug().Err(err).Msgf("%s has fields that vt does not use", path)
	}
}

// controlCharacterLine returns the line of the first text in node that holds a
// control character other than a tab or a line break, and 0 when there is none.
func controlCharacterLine(node *yaml.Node) int {
	if strings.ContainsFunc(node.Value, func(r rune) bool { return unicode.IsControl(r) && r != '\n' && r != '\t' }) {
		return node.Line
	}
	for _, child := range node.Content {
		if line := controlCharacterLine(child); line > 0 {
			return line
		}
	}
	return 0
}
