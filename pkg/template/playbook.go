package template

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"

	"github.com/happyhackingspace/vt/internal/ui"
	"github.com/rs/zerolog/log"
)

var playbookIDRegex = regexp.MustCompile(`^vt-pb-\d+$`)

// PlaybookInfo contains metadata about a playbook.
type PlaybookInfo struct {
	Name        string `yaml:"name"`
	Description string `yaml:"description"`
	Author      string `yaml:"author"`
}

// Playbook groups multiple template IDs to run together.
type Playbook struct {
	ID        string       `yaml:"id"`
	Info      PlaybookInfo `yaml:"info"`
	Templates []string     `yaml:"templates"`
}

// playbooksDirName is the directory inside the template repo that holds playbook files.
const playbooksDirName = "playbooks"

// loadPlaybooksFromDir scans a playbooks directory and returns all valid playbooks indexed by their ID.
func loadPlaybooksFromDir(pbDir string) (map[string]Playbook, error) {
	playbooks := make(map[string]Playbook)

	entries, err := os.ReadDir(pbDir)
	if err != nil {
		return nil, fmt.Errorf("failed to read playbooks directory: %w", err)
	}

	for _, entry := range entries {
		if entry.IsDir() || strings.HasPrefix(entry.Name(), ".") {
			continue
		}
		ext := strings.ToLower(filepath.Ext(entry.Name()))
		if ext != ".yaml" && ext != ".yml" {
			continue
		}

		pb, err := loadPlaybookFromFile(filepath.Join(pbDir, entry.Name()))
		expectedID := strings.TrimSuffix(entry.Name(), filepath.Ext(entry.Name()))
		if err == nil && pb.ID != expectedID {
			err = fmt.Errorf("playbook id '%s' must match filename '%s'", pb.ID, expectedID)
		}
		if _, exists := playbooks[pb.ID]; err == nil && exists {
			err = errors.New("the id is already used")
		}
		if err != nil {
			log.Warn().Err(err).Msgf("skipping playbook %q", entry.Name())
			continue
		}

		playbooks[pb.ID] = pb
	}

	return playbooks, nil
}

// GetPlaybookByID retrieves a playbook by its ID.
func GetPlaybookByID(playbooks map[string]Playbook, id string) (*Playbook, error) {
	pb, ok := playbooks[id]
	if !ok || pb.ID == "" {
		return nil, fmt.Errorf("playbook '%s' not found", id)
	}
	return &pb, nil
}

// String returns the fields of the playbook that have a value, one on a line.
func (pb Playbook) String() string {
	return ui.Details(ui.Style{}, pb.Fields()...)
}

// Fields returns the details of the playbook as name and value pairs, like
// Template.Fields.
func (pb Playbook) Fields() [][2]string {
	return [][2]string{
		{"ID", pb.ID},
		{"Name", pb.Info.Name},
		{"Author", pb.Info.Author},
		{"Description", pb.Info.Description},
		{"Templates", strings.Join(pb.Templates, "\n")},
	}
}

// Validate checks that the playbook has the required fields.
func (pb Playbook) Validate() error {
	if pb.ID == "" {
		return fmt.Errorf("playbook: id cannot be empty")
	}
	if !playbookIDRegex.MatchString(pb.ID) {
		return fmt.Errorf("playbook '%s': id must follow the format vt-pb-<number>", pb.ID)
	}
	if pb.Info.Name == "" {
		return fmt.Errorf("playbook '%s': info.name cannot be empty", pb.ID)
	}
	if len(pb.Templates) == 0 {
		return fmt.Errorf("playbook '%s': templates list cannot be empty", pb.ID)
	}
	seen := make(map[string]bool, len(pb.Templates))
	for _, id := range pb.Templates {
		if id == "" {
			return fmt.Errorf("playbook '%s': template id cannot be empty", pb.ID)
		}
		if seen[id] {
			return fmt.Errorf("playbook '%s': duplicate template id '%s'", pb.ID, id)
		}
		seen[id] = true
	}
	return nil
}
