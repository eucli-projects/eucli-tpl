package search

import (
	"sort"
	"strings"

	"eucli-tpl/internal/exitcode"
	"eucli-tpl/internal/model"
)

// Options controls preset search filtering across local and GitHub sources.
type Options struct {
	Query         string
	SourceType    string // "" | "local" | "github"
	Tag           string
	CaseSensitive bool
	Limit         int
}

// Match represents one matched template preset with ranked hit locations.
type Match struct {
	Name        string   `json:"name"`
	Description string   `json:"description,omitempty"`
	Tags        []string `json:"tags,omitempty"`
	SourceTypes []string `json:"sourceTypes"`
	MatchedIn   []string `json:"matchedIn"`
	Snippet     string   `json:"snippet,omitempty"`
}

type scoredMatch struct {
	score int
	match Match
}

type matcher struct {
	needle        string
	caseSensitive bool
}

func (m matcher) contains(s string) bool {
	if m.caseSensitive {
		return strings.Contains(s, m.needle)
	}
	return strings.Contains(strings.ToLower(s), m.needle)
}

func (m matcher) equals(s string) bool {
	if m.caseSensitive {
		return s == m.needle
	}
	return strings.EqualFold(s, m.needle)
}

// Query searches flat template presets deterministically across local and GitHub entries.
func Query(presets map[string]model.Preset, opts Options) ([]Match, error) {
	q := strings.TrimSpace(opts.Query)
	if q == "" {
		return nil, exitcode.InvalidArg("检索关键词不能为空")
	}
	st := strings.ToLower(strings.TrimSpace(opts.SourceType))
	if st != "" && st != model.SourceTypeLocal && st != model.SourceTypeGitHub {
		return nil, exitcode.InvalidArg("筛选源类型 --source-type 仅支持 local 或 github")
	}
	if opts.Limit < 0 {
		return nil, exitcode.InvalidArg("检索条数 --limit 不能为负数")
	}

	needle := q
	if !opts.CaseSensitive {
		needle = strings.ToLower(q)
	}
	m := matcher{needle: needle, caseSensitive: opts.CaseSensitive}
	tagFilter := strings.TrimSpace(opts.Tag)

	var scored []scoredMatch
	for _, p := range presets {
		if !passesFilters(p, st, tagFilter) {
			continue
		}
		if sm, ok := scorePreset(p, m); ok {
			scored = append(scored, sm)
		}
	}

	sort.Slice(scored, func(i, j int) bool {
		if scored[i].score != scored[j].score {
			return scored[i].score > scored[j].score
		}
		return scored[i].match.Name < scored[j].match.Name
	})

	if opts.Limit > 0 && len(scored) > opts.Limit {
		scored = scored[:opts.Limit]
	}

	out := make([]Match, len(scored))
	for i, s := range scored {
		out[i] = s.match
	}
	return out, nil
}

func passesFilters(p model.Preset, sourceType, tagFilter string) bool {
	if tagFilter != "" && !hasTag(p.Tags, tagFilter) {
		return false
	}
	if sourceType == "" {
		return true
	}
	for _, e := range p.Entries {
		if e.SourceType == sourceType {
			return true
		}
	}
	return false
}

func scorePreset(p model.Preset, m matcher) (scoredMatch, bool) {
	score := 0
	var locs []string
	snippet := ""

	if m.equals(p.Name) {
		score += 100
		locs = append(locs, "name")
	} else if m.contains(p.Name) {
		score += 70
		locs = append(locs, "name")
	}
	if p.Description != "" && m.contains(p.Description) {
		score += 40
		locs = append(locs, "description")
		snippet = p.Description
	}
	if matchAnyTag(p.Tags, m) {
		score += 35
		locs = append(locs, "tags")
	}

	entryScore, entryLocs, entrySnip := matchEntries(p.Entries, m)
	score += entryScore
	locs = append(locs, entryLocs...)
	if snippet == "" {
		snippet = entrySnip
	}

	if score == 0 {
		return scoredMatch{}, false
	}
	return scoredMatch{
		score: score,
		match: Match{
			Name:        p.Name,
			Description: p.Description,
			Tags:        append([]string(nil), p.Tags...),
			SourceTypes: collectSourceTypes(p.Entries),
			MatchedIn:   dedupStrings(locs),
			Snippet:     snippet,
		},
	}, true
}

func matchEntries(entries []model.SourceEntry, m matcher) (int, []string, string) {
	score := 0
	var locs []string
	snippet := ""
	for _, e := range entries {
		if e.SourceType == model.SourceTypeLocal && m.contains(e.Source) {
			score += 25
			locs = append(locs, "local")
			if snippet == "" {
				snippet = e.Source
			}
		}
		if e.SourceType == model.SourceTypeGitHub {
			label := e.Repo
			if e.Ref != "" {
				label += "@" + e.Ref
			}
			if e.SubPath != "" {
				label += ":" + e.SubPath
			}
			if m.contains(e.Repo) || m.contains(e.Ref) || m.contains(e.SubPath) {
				score += 25
				locs = append(locs, "github")
				if snippet == "" {
					snippet = label
				}
			}
		}
		if e.Dest != "" && m.contains(e.Dest) {
			score += 15
			locs = append(locs, "dest")
			if snippet == "" {
				snippet = e.Dest
			}
		}
	}
	return score, locs, snippet
}

func collectSourceTypes(entries []model.SourceEntry) []string {
	seen := make(map[string]bool)
	var out []string
	for _, e := range entries {
		if !seen[e.SourceType] {
			seen[e.SourceType] = true
			out = append(out, e.SourceType)
		}
	}
	sort.Strings(out)
	return out
}

func matchAnyTag(tags []string, m matcher) bool {
	for _, t := range tags {
		if m.contains(t) {
			return true
		}
	}
	return false
}

func hasTag(tags []string, want string) bool {
	for _, t := range tags {
		if strings.EqualFold(t, want) {
			return true
		}
	}
	return false
}

func dedupStrings(in []string) []string {
	seen := make(map[string]bool, len(in))
	var out []string
	for _, s := range in {
		if !seen[s] {
			seen[s] = true
			out = append(out, s)
		}
	}
	return out
}
