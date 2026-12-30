package template

import (
	"fmt"
	"path/filepath"
	"regexp"
	"strings"
)

var (
	// The ID is also the Compose project name, so two IDs never share a deployment.
	templateIDRegex = regexp.MustCompile(`^vt-[a-z0-9][a-z0-9_-]*$`)
	// providerPathPattern is the part of the provider path rules that a schema
	// can say: the file is a YAML file.
	providerPathPattern = `\.ya?ml$`
	allowedProviderExts = map[string]bool{
		".yml":  true,
		".yaml": true,
	}
)

// Validate validates the template structure and content.
func (template Template) Validate() error {
	if template.ID == "" {
		return fmt.Errorf("id can not be empty")
	}

	if !templateIDRegex.MatchString(template.ID) {
		return fmt.Errorf("template %q: id must start with vt- and use only a-z, 0-9, _ and -", template.ID)
	}

	if len(template.Providers) == 0 {
		return fmt.Errorf("template '%s': no providers specified in the template", template.ID)
	}

	for k, v := range template.Providers {
		pcError := v.Validate(template.ID, k)
		if pcError != nil {
			return pcError
		}
	}

	infoError := template.Info.Validate(template.ID)
	if infoError != nil {
		return infoError
	}

	if template.Flag != nil && template.Flag.Location == "" {
		return fmt.Errorf("template '%s': flag.location can not be empty", template.ID)
	}

	return nil
}

// Validate validates the info structure and content.
func (info Info) Validate(templateID string) error {
	if info.Name == "" {
		return fmt.Errorf("template '%s': name can not be empty", templateID)
	}
	if info.Author == "" {
		return fmt.Errorf("template '%s': author can not be empty", templateID)
	}
	if len(info.Targets) == 0 {
		return fmt.Errorf("template '%s': targets can not be empty", templateID)
	}
	if info.Type == "" {
		return fmt.Errorf("template '%s': type can not be empty", templateID)
	}
	if len(info.Tags) == 0 {
		return fmt.Errorf("template '%s': tags can not be empty", templateID)
	}
	return nil
}

// Validate validates the provider configuration structure and content.
func (pc ProviderConfig) Validate(templateID, name string) error {
	providerPath := pc.Path
	if providerPath == "" {
		return fmt.Errorf("template '%s', provider '%s': path is empty", templateID, name)
	}

	// "/etc/x" is not absolute on Windows, where it names a path on the current drive.
	if filepath.IsAbs(providerPath) || strings.HasPrefix(filepath.ToSlash(providerPath), "/") {
		return fmt.Errorf("template '%s', provider '%s': absolute paths are not allowed", templateID, name)
	}

	if strings.Contains(providerPath, "..") {
		return fmt.Errorf("template '%s', provider '%s': path contains invalid '..' segments", templateID, name)
	}

	ext := filepath.Ext(providerPath)
	if !isAllowedExtension(ext) {
		return fmt.Errorf("template '%s', provider '%s': provider file must have one of the allowed extensions: %v", templateID, name, allowedProviderExts)
	}

	return nil
}

func isAllowedExtension(ext string) bool {
	return allowedProviderExts[ext]
}
