//go:build mygo_v0_pending

package app

import (
	"context"

	"gotero/internal/cite"
	"gotero/internal/wordint"
)

type wordRenderer struct{ a *App }

func (r *wordRenderer) Render(ctx context.Context, req wordint.RenderRequest) (*wordint.RenderResult, error) {
	svc, err := r.a.citeRuntime()
	if err != nil {
		return nil, err
	}
	return wordRender(ctx, svc, req)
}

func wordRender(ctx context.Context, svc *cite.Service, req wordint.RenderRequest) (*wordint.RenderResult, error) {
	format := req.Format
	if format == "" {
		format = wordint.FormatRTF
	}
	engine, err := svc.Acquire(ctx, req.StyleID, req.Locale, format)
	if err != nil {
		return nil, err
	}
	if len(req.Items) > 0 {
		if err := engine.Put(ctx, req.Items...); err != nil {
			return nil, err
		}
	}
	doc := cite.DocumentRequest{
		Format:         format,
		Uncited:        req.Uncited,
		Bibliography:   req.Bibliography,
		AutoAbbreviate: req.AutoAbbreviate,
		LinkCitations:  req.LinkCitations,
	}
	for _, cluster := range req.Clusters {
		items := make([]cite.CitationItem, 0, len(cluster.Items))
		for _, item := range cluster.Items {
			items = append(items, cite.CitationItem{
				ID:             item.ID,
				Locator:        item.Locator,
				Label:          item.Label,
				Prefix:         item.Prefix,
				Suffix:         item.Suffix,
				SuppressAuthor: item.SuppressAuthor,
				AuthorOnly:     item.AuthorOnly,
			})
		}
		doc.Clusters = append(doc.Clusters, cite.DocumentCluster{
			ID:        cluster.ID,
			NoteIndex: cluster.NoteIndex,
			Items:     items,
		})
	}
	result, err := engine.RenderDocument(ctx, doc)
	if err != nil {
		return nil, err
	}
	out := &wordint.RenderResult{Clusters: result.Clusters}
	if result.HasBib {
		bib := &wordint.RenderedBibliography{Params: result.Params}
		for _, entry := range result.Entries {
			bib.Entries = append(bib.Entries, wordint.RenderedEntry{ID: entry.ID, Text: entry.Text})
		}
		out.Bibliography = bib
	}
	return out, nil
}

func (r *wordRenderer) StyleInfo(ctx context.Context, styleID, locale string) (wordint.StyleInfo, error) {
	svc, err := r.a.citeRuntime()
	if err != nil {
		return wordint.StyleInfo{}, err
	}
	return wordStyleInfo(ctx, svc, styleID, locale)
}

func wordStyleInfo(ctx context.Context, svc *cite.Service, styleID, locale string) (wordint.StyleInfo, error) {
	engine, err := svc.Acquire(ctx, styleID, locale, "text")
	if err != nil {
		return wordint.StyleInfo{}, err
	}
	if err := engine.EnsureReady(ctx); err != nil {
		return wordint.StyleInfo{}, err
	}
	return wordint.StyleInfo{Class: engine.Class(), HasBibliography: engine.HasBibliography()}, nil
}
