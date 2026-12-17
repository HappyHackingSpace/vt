package cli

import (
	"maps"
	"os"
	"slices"
	"strings"

	"github.com/rs/zerolog/log"
	"github.com/spf13/cobra"
)

// completeFlag sets the function that gives the shell the values of a flag.
func completeFlag(cmd *cobra.Command, flag string, complete func(cmd *cobra.Command, toComplete string) []cobra.Completion) {
	err := cmd.RegisterFlagCompletionFunc(flag,
		func(cmd *cobra.Command, _ []string, toComplete string) ([]cobra.Completion, cobra.ShellCompDirective) {
			return complete(cmd, toComplete), cobra.ShellCompDirectiveNoFileComp
		})
	if err != nil {
		log.Fatal().Msgf("%v", err)
	}
}

// loadForCompletion loads the templates if they are on the disk. The Tab key
// must not clone the templates repository.
func (c *CLI) loadForCompletion(cmd *cobra.Command) bool {
	if _, err := os.Stat(c.app.Config.TemplatesPath); err != nil {
		return false
	}
	return c.app.LoadTemplates(cmd.Context()) == nil
}

func (c *CLI) completeTemplateID(cmd *cobra.Command, _ string) []cobra.Completion {
	if !c.loadForCompletion(cmd) {
		return nil
	}
	var ids []cobra.Completion
	for id, template := range c.app.Templates {
		ids = append(ids, cobra.CompletionWithDesc(id, template.Info.Name))
	}
	slices.Sort(ids)
	return ids
}

func (c *CLI) completePlaybookID(cmd *cobra.Command, _ string) []cobra.Completion {
	if !c.loadForCompletion(cmd) {
		return nil
	}
	var ids []cobra.Completion
	for id, playbook := range c.app.Playbooks {
		ids = append(ids, cobra.CompletionWithDesc(id, playbook.Info.Name))
	}
	slices.Sort(ids)
	return ids
}

// completeDeployedID returns the labs that stop can remove. Like stop, it does
// not need their templates.
func (c *CLI) completeDeployedID(cmd *cobra.Command, _ string) []cobra.Completion {
	var ids []cobra.Completion
	for _, prov := range c.app.Providers {
		deployments, err := prov.List(cmd.Context())
		if err != nil {
			continue
		}
		for _, deployment := range deployments {
			ids = append(ids, deployment.TemplateID)
		}
	}
	slices.Sort(ids)
	return ids
}

// completeTags completes the last tag of a comma-separated list.
func (c *CLI) completeTags(cmd *cobra.Command, toComplete string) []cobra.Completion {
	if !c.loadForCompletion(cmd) {
		return nil
	}
	before := toComplete[:strings.LastIndex(toComplete, ",")+1]
	tags := map[cobra.Completion]bool{}
	for _, template := range c.app.Templates {
		for _, tag := range template.Info.Tags {
			tags[before+strings.ToLower(strings.TrimSpace(tag))] = true
		}
	}
	return slices.Sorted(maps.Keys(tags))
}

func (c *CLI) completeProvider(*cobra.Command, string) []cobra.Completion {
	return c.providerNames()
}
