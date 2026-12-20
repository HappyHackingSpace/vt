package template

import (
	"cmp"
	"slices"
	"strconv"
	"strings"
)

// GetFiltered returns templates matching the given filter and tags, newest first.
// Templates whose ID has the vt-YEAR-NUMBER form are listed before the rest,
// ordered by year then number in descending order (both compared as integers, so
// vt-2026-117635 precedes vt-2026-1207). Year-less lab IDs such as vt-dvwa follow,
// sorted alphabetically.
//
// filter is matched as a case-insensitive substring against the template ID, name
// and tags. tags are matched exactly (case-insensitive, whitespace-trimmed) against
// template tags with OR logic across the given tags. When both filter and tags
// are provided, a template must satisfy both conditions.
func GetFiltered(templates map[string]Template, filter string, tags []string) []Template {
	normalizedFilter := strings.ToLower(strings.TrimSpace(filter))
	normalizedTags := normalizeTags(tags)

	matched := make([]Template, 0, len(templates))
	for _, tmpl := range templates {
		if normalizedFilter != "" && !matchesFilter(tmpl, normalizedFilter) {
			continue
		}
		if len(normalizedTags) > 0 && !matchesAnyTag(tmpl, normalizedTags) {
			continue
		}
		matched = append(matched, tmpl)
	}

	slices.SortFunc(matched, func(a, b Template) int {
		ay, an, aDated := releaseKey(a.ID)
		by, bn, bDated := releaseKey(b.ID)
		if aDated != bDated { // dated IDs rank before year-less lab IDs
			if aDated {
				return -1
			}
			return 1
		}
		if !aDated { // both year-less: keep a stable alphabetical order
			return strings.Compare(a.ID, b.ID)
		}
		if ay != by {
			return cmp.Compare(by, ay) // newer year first
		}
		if an != bn {
			return cmp.Compare(bn, an) // higher number first
		}
		return strings.Compare(a.ID, b.ID)
	})

	return matched
}

// releaseKey parses an ID of the form vt-YEAR-NUMBER into its year and number.
// dated reports whether the ID carries both, so that year-less IDs (vt-dvwa) can
// be grouped apart from dated ones (vt-2026-1207).
func releaseKey(id string) (year, number int, dated bool) {
	parts := strings.Split(id, "-")
	if len(parts) != 3 {
		return 0, 0, false
	}
	year, errYear := strconv.Atoi(parts[1])
	number, errNumber := strconv.Atoi(parts[2])
	if errYear != nil || errNumber != nil {
		return 0, 0, false
	}
	return year, number, true
}

func normalizeTags(tags []string) []string {
	normalized := make([]string, 0, len(tags))
	for _, tag := range tags {
		trimmed := strings.ToLower(strings.TrimSpace(tag))
		if trimmed != "" {
			normalized = append(normalized, trimmed)
		}
	}
	return normalized
}

func matchesFilter(tmpl Template, normalizedFilter string) bool {
	texts := append([]string{tmpl.ID, tmpl.Info.Name}, tmpl.Info.Tags...)
	return slices.ContainsFunc(texts, func(text string) bool {
		return strings.Contains(strings.ToLower(text), normalizedFilter)
	})
}

func matchesAnyTag(tmpl Template, normalizedTags []string) bool {
	for _, tag := range tmpl.Info.Tags {
		if slices.Contains(normalizedTags, strings.ToLower(strings.TrimSpace(tag))) {
			return true
		}
	}
	return false
}
