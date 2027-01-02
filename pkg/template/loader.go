package template

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/rs/zerolog/log"
)

// TemplateRemoteRepository is the remote URL for the templates repository.
const TemplateRemoteRepository string = "https://github.com/HappyHackingSpace/vt-templates"

// maxScanDepth is how many directories below a category a template can be. A
// directory that is deeper is skipped.
const maxScanDepth = 10

// DockerComposeProvider is the name of the Docker Compose provider, also in the
// providers field of a template.
const DockerComposeProvider = "docker-compose"

var errNoPath = errors.New("the path of the templates is unknown: cannot find the home directory")

// LoadRepo loads all templates and playbooks from the given repository path in a
// single directory scan. Clones the repo first if it doesn't exist locally.
//
// An invalid template or playbook is logged as a warning and left out, so that
// it does not block the others. So is a directory that cannot be read or that is
// deeper than maxScanDepth. When two share an ID, the first one found is kept.
// A repository with no valid template and no valid playbook is an error.
func LoadRepo(ctx context.Context, repoPath string) (map[string]Template, map[string]Playbook, error) {
	if repoPath == "" {
		return nil, nil, errNoPath
	}
	if _, err := os.Stat(repoPath); os.IsNotExist(err) {
		log.Info().Msg("Fetching templates for the first time")
		if err := syncTemplatesRepo(ctx, repoPath); err != nil {
			return nil, nil, fmt.Errorf("failed to clone templates repository: %w", err)
		}
	}

	templates := make(map[string]Template)
	playbooks := make(map[string]Playbook)

	entries, err := os.ReadDir(repoPath)
	if err != nil {
		return nil, nil, fmt.Errorf("failed to read directory %s: %w", repoPath, err)
	}

	for _, entry := range entries {
		if strings.HasPrefix(entry.Name(), ".") || !entry.IsDir() {
			continue
		}

		entryPath := filepath.Join(repoPath, entry.Name())

		if entry.Name() == playbooksDirName {
			pbs, err := loadPlaybooksFromDir(entryPath)
			if err != nil {
				log.Warn().Err(err).Msgf("skipping directory %q", entryPath)
				continue
			}
			for id, pb := range pbs {
				playbooks[id] = pb
			}
			continue
		}

		categoryTemplates, err := loadTemplatesFromCategory(entryPath, entry.Name())
		if err != nil {
			return nil, nil, err
		}
		for id, tmpl := range categoryTemplates {
			if _, exists := templates[id]; exists {
				log.Warn().Msgf("skipping template '%s' in %s: the id is already used", id, entry.Name())
				continue
			}
			templates[id] = tmpl
		}
	}

	if len(templates) == 0 && len(playbooks) == 0 {
		return nil, nil, fmt.Errorf("no templates in %s, run 'vt template update' to download them", repoPath)
	}
	for _, id := range slices.Sorted(maps.Keys(playbooks)) {
		for _, templateID := range playbooks[id].Templates {
			if _, exists := templates[templateID]; !exists {
				log.Warn().Msgf("playbook '%s' names template '%s', which does not exist", id, templateID)
			}
		}
	}

	return templates, playbooks, nil
}

// SyncTemplates downloads or updates all templates from the remote repository.
func SyncTemplates(ctx context.Context, repoPath string) error {
	if repoPath == "" {
		return errNoPath
	}
	if err := syncTemplatesRepo(ctx, repoPath); err != nil {
		return fmt.Errorf("failed to sync templates: %w", err)
	}
	return nil
}

// GetDockerComposePath finds and returns the docker-compose file path for a given template ID.
// Returns the absolute path to the compose file and its working directory.
func GetDockerComposePath(templateID, repoPath string) (composePath string, workingDir string, err error) {
	dirEntries, err := os.ReadDir(repoPath)
	if err != nil {
		return "", "", fmt.Errorf("failed to read templates directory: %w", err)
	}

	for _, entry := range dirEntries {
		if strings.HasPrefix(entry.Name(), ".") || !entry.IsDir() {
			continue
		}

		categoryPath := filepath.Join(repoPath, entry.Name())
		templateDir, err := findTemplateInCategory(categoryPath, templateID)
		if err != nil {
			log.Debug().Err(err).Msgf("failed to find template %q in category %q", templateID, categoryPath)
			continue
		}
		if templateDir == "" {
			continue
		}

		tmpl, err := loadTemplate(templateDir)
		if err != nil {
			log.Debug().Err(err).Msgf("failed to load template %q from directory %q", templateID, templateDir)
			continue
		}

		if tmpl.ID != templateID {
			continue
		}

		return tmpl.DockerComposePath()
	}

	return "", "", fmt.Errorf("docker-compose file for template %q not found", templateID)
}

// DockerComposePath returns the path of the docker-compose file of a template
// that LoadRepo returned, and the directory that holds the file.
func (t Template) DockerComposePath() (composePath string, workingDir string, err error) {
	providerConfig, exists := t.Providers[DockerComposeProvider]
	if !exists {
		return "", "", fmt.Errorf("template %q missing docker-compose provider configuration", t.ID)
	}
	composePath = filepath.Join(t.Dir, providerConfig.Path)
	if err := checkInside(t.Dir, providerConfig.Path); err != nil {
		return "", "", fmt.Errorf("template %q has invalid docker-compose path %q: %w", t.ID, composePath, err)
	}
	return composePath, filepath.Dir(composePath), nil
}

// loadTemplatesFromCategory loads all templates within a single category
// directory. It warns about a directory that it cannot scan and goes on with
// the next one.
func loadTemplatesFromCategory(categoryPath, categoryName string) (map[string]Template, error) {
	templates := make(map[string]Template)

	err := filepath.WalkDir(categoryPath, func(path string, d os.DirEntry, err error) error {
		if err != nil {
			// WalkDir could not read path. It goes on with what comes after it.
			log.Warn().Err(err).Msgf("skipping directory %q", path)
			return nil
		}

		if path == categoryPath {
			return nil
		}

		if strings.HasPrefix(d.Name(), ".") {
			if d.IsDir() {
				return filepath.SkipDir
			}
			return nil
		}

		// Also true for a symlink. SkipDir would skip its siblings too.
		if !d.IsDir() {
			return nil
		}

		relPath, err := filepath.Rel(categoryPath, path)
		if err != nil {
			return fmt.Errorf("failed to get relative path: %w", err)
		}
		if strings.Count(relPath, string(filepath.Separator))+1 > maxScanDepth {
			log.Warn().Msgf("skipping directory %q: it is more than %d directories below %s", path, maxScanDepth, categoryName)
			return filepath.SkipDir
		}

		if isTemplateDirectory(path) {
			tmpl, err := loadTemplate(path)
			if err == nil && tmpl.ID != d.Name() {
				err = fmt.Errorf("template id '%s' and directory name '%s' should match", tmpl.ID, d.Name())
			}
			if _, exists := templates[tmpl.ID]; err == nil && exists {
				err = errors.New("the id is already used")
			}
			if err != nil {
				log.Warn().Err(err).Msgf("skipping template %q", path)
				return filepath.SkipDir
			}
			templates[tmpl.ID] = tmpl
			return filepath.SkipDir
		}

		return nil
	})

	if err != nil {
		return nil, fmt.Errorf("error scanning category %s: %w", categoryName, err)
	}

	return templates, nil
}

// findTemplateInCategory recursively searches for a template directory within a
// category. It skips the directories that loadTemplatesFromCategory skips, so
// that both find the same templates. Only that one warns about them.
func findTemplateInCategory(categoryPath, templateID string) (string, error) {
	var foundPath string
	err := filepath.WalkDir(categoryPath, func(path string, d os.DirEntry, err error) error {
		if err != nil {
			return nil
		}

		if path != categoryPath {
			relPath, err := filepath.Rel(categoryPath, path)
			if err != nil {
				return fmt.Errorf("failed to get relative path: %w", err)
			}
			if strings.Count(relPath, string(filepath.Separator))+1 > maxScanDepth {
				return filepath.SkipDir
			}
		}

		if strings.HasPrefix(d.Name(), ".") {
			if d.IsDir() {
				return filepath.SkipDir
			}
			return nil
		}

		if !d.IsDir() {
			return nil
		}

		if isTemplateDirectory(path) {
			if d.Name() == templateID {
				foundPath = path
				return filepath.SkipAll
			}
			return filepath.SkipDir
		}

		return nil
	})

	return foundPath, err
}

// checkInside returns an error when name does not exist in dir, or is a link that
// leaves dir.
func checkInside(dir, name string) error {
	root, err := os.OpenRoot(dir)
	if err != nil {
		return err
	}
	defer root.Close() //nolint:errcheck

	_, err = root.Stat(name)
	return err
}

// isTemplateDirectory reports whether a directory contains an index.yaml file.
func isTemplateDirectory(dirPath string) bool {
	_, err := os.Stat(filepath.Join(dirPath, "index.yaml"))
	return err == nil
}
