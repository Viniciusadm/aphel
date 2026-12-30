package site

import (
	"cmp"
	"context"
	"slices"
	"strings"

	"aphel/contracts/publication"
	"aphel/contracts/site"
	"aphel/organization"
)

const mostRecent = 5

type statusLink struct {
	Label string `json:"label"`
	URL   string `json:"url"`
}

type contentCount struct {
	RecordType string `json:"record_type"`
	Label      string `json:"label"`
	Published  int    `json:"published"`
	Drafts     int    `json:"drafts"`
}

type recentRecord struct {
	RecordType  string  `json:"record_type"`
	RecordID    string  `json:"record_id"`
	Title       string  `json:"title"`
	URL         string  `json:"url"`
	PublishedAt *string `json:"published_at"`
}

type siteStatus struct {
	BaseURL   string         `json:"base_url"`
	Indexing  bool           `json:"indexing"`
	Home      *statusLink    `json:"home"`
	MenuItems int            `json:"menu_items"`
	Named     bool           `json:"named"`
	HasLogo   bool           `json:"has_logo"`
	Languages int            `json:"languages"`
	Content   []contentCount `json:"content"`
	Recent    []recentRecord `json:"recent"`
}

func (s *siteRuntime) status(ctx context.Context) (*siteStatus, error) {
	config, settings, err := settingsOf(ctx)
	if err != nil {
		return nil, err
	}
	found := &siteStatus{
		BaseURL: config.SiteBaseURL(), Indexing: settings.Indexing, MenuItems: len(settings.Navigation), Languages: len(settings.Languages),
		Content: []contentCount{}, Recent: []recentRecord{},
	}
	base := strings.TrimRight(found.BaseURL, "/")
	home, err := s.homeTarget(ctx, settings, "")
	if err != nil {
		return nil, err
	}
	if home != nil {
		found.Home = &statusLink{filledRaw(home.label), base + "/"}
	}
	look, err := resolvedAppearance(ctx, nil)
	if err != nil {
		return nil, err
	}
	profile, err := organization.Find(ctx)
	if err != nil {
		return nil, err
	}
	found.Named = firstText(look, "name") != "" || profile != nil && strings.TrimSpace(profile.Name) != ""
	found.HasLogo = firstText(look, "logo") != "" || profile != nil && profile.Logo != nil
	seen := map[string]bool{}
	for index := range s.exposures {
		exposure := s.exposures[index].Exposure
		if seen[exposure.Entity] || !exposure.Exposes(stateField) {
			continue
		}
		seen[exposure.Entity] = true
		if err := s.contentStatus(ctx, found, exposure, base); err != nil {
			return nil, err
		}
	}
	slices.SortStableFunc(found.Recent, func(left, right recentRecord) int {
		return cmp.Compare(filledRaw(right.PublishedAt), filledRaw(left.PublishedAt))
	})
	found.Recent = found.Recent[:min(len(found.Recent), mostRecent)]
	return found, nil
}

func (s *siteRuntime) contentStatus(ctx context.Context, found *siteStatus, exposure *site.Exposure, base string) error {
	counted := contentCount{RecordType: exposure.Entity, Label: exposure.Entity}
	labels, err := customLabels(ctx, exposure.Entity)
	if err != nil {
		return err
	}
	if labels != nil {
		counted.Label = labels.Plural
	}
	if counted.Published, err = countOf(ctx, exposure, publication.Published); err != nil {
		return err
	}
	if counted.Drafts, err = countOf(ctx, exposure, publication.Draft); err != nil {
		return err
	}
	found.Content = append(found.Content, counted)
	recent := &listing{exposure: exposure, limit: mostRecent}
	if exposure.Exposes(publishedAt) {
		recent.sort = "-" + publishedAt
	}
	records, _, err := recent.run(ctx)
	if err != nil {
		return err
	}
	if err := s.annotatePrefixes(ctx, exposure.Entity, records); err != nil {
		return err
	}
	for _, record := range records {
		path, title, id := s.recordPath(exposure.Entity, record), firstText(record, "title", "name"), textAt(record, "id")
		if path == "" || title == "" || id == "" {
			continue
		}
		shown := recentRecord{RecordType: exposure.Entity, RecordID: id, Title: title, URL: base + path}
		if moment := firstText(record, publishedAt); moment != "" {
			shown.PublishedAt = &moment
		}
		found.Recent = append(found.Recent, shown)
	}
	return nil
}
