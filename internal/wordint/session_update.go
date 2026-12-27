package wordint

import (
	"context"
	"errors"
	"fmt"
	"sort"
	"strconv"
	"strings"
)

func (s *Session) UpdateDocument(ctx context.Context, forceCitations int, forceBibliography, ignoreCitationChanges bool) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	if !s.loaded {
		if err := s.UpdateFromDocument(ctx, ForceCitationsFalse); err != nil {
			return err
		}
	}

	dropBibs := len(s.citations) == 0
	var res *RenderResult
	if len(s.citations) > 0 {
		out, err := s.render(ctx, s.citations, len(s.bibliographies) > 0)
		if err != nil {
			return err
		}
		res = out
	}

	if len(s.bibliographies) > 0 && dropBibs {
		for _, b := range s.bibliographies {
			if idx := s.bibliographyIndex(b); idx >= 0 {
				s.deleteFields[idx] = true
			}
		}
	}

	indices := make([]int, 0, len(s.citations))
	for _, c := range s.citations {
		indices = append(indices, c.index)
	}
	sort.Sort(sort.Reverse(sort.IntSlice(indices)))
	for _, i := range indices {
		c := s.citationByIndex[i]
		if c == nil {
			continue
		}
		text := ""
		if res != nil {
			text = res.Clusters[c.Data.CitationID]
		}
		if err := s.updateCitationField(c, text, forceCitations, ignoreCitationChanges); err != nil {
			return err
		}
	}

	if len(s.bibliographies) > 0 && !dropBibs {
		for _, b := range s.bibliographies {
			if err := s.updateBibliographyField(b, forceBibliography, res); err != nil {
				return err
			}
		}
	}

	if err := s.applyFieldRemovals(); err != nil {
		return err
	}
	if dropBibs && len(s.bibliographies) > 0 {
		s.bibliographies = nil
		s.bibUncited = nil
		s.bibOmitted = nil
		s.bibCustom = map[string]string{}
		if s.Data != nil {
			s.Data.BibSet = false
		}
	}
	return s.writeDocumentData()
}

func (s *Session) bibliographyIndex(b *SessionBibliography) int {
	for i, f := range s.fields {
		eq, err := f.Equals(b.Field)
		if err == nil && eq {
			return i
		}
	}
	return -1
}

func (s *Session) applyFieldRemovals() error {
	codes := make([]int, 0, len(s.removeCode))
	for i := range s.removeCode {
		codes = append(codes, i)
	}
	sort.Sort(sort.Reverse(sort.IntSlice(codes)))
	for _, i := range codes {
		if i < 0 || i >= len(s.fields) {
			continue
		}
		if err := s.fields[i].RemoveCode(); err != nil {
			return err
		}
	}
	deletes := make([]int, 0, len(s.deleteFields))
	for i := range s.deleteFields {
		deletes = append(deletes, i)
	}
	sort.Sort(sort.Reverse(sort.IntSlice(deletes)))
	for _, i := range deletes {
		if i < 0 || i >= len(s.fields) {
			continue
		}
		if err := s.fields[i].Delete(); err != nil {
			return err
		}
	}
	s.removeCode = map[int]bool{}
	s.deleteFields = map[int]bool{}
	return nil
}

func (s *Session) render(ctx context.Context, citations []*SessionCitation, withBibliography bool) (*RenderResult, error) {
	if s.deps.Renderer == nil {
		return nil, ErrNotImplemented
	}
	req := s.renderRequest(citations, withBibliography)
	res, err := s.deps.Renderer.Render(ctx, req)
	if err != nil {
		return nil, err
	}
	if res == nil {
		res = &RenderResult{Clusters: map[string]string{}}
	}
	if res.Clusters == nil {
		res.Clusters = map[string]string{}
	}
	return res, nil
}

func (s *Session) renderRequest(citations []*SessionCitation, withBibliography bool) RenderRequest {
	prefs := s.Data.Prefs
	req := RenderRequest{
		StyleID:        prefs.StyleID,
		Locale:         prefs.Locale,
		Format:         FormatRTF,
		Bibliography:   withBibliography,
		AutoAbbreviate: prefs.AutoAbbreviate,
		LinkCitations:  prefs.BidirectionalLinks,
	}
	seen := map[string]bool{}
	for _, c := range citations {
		if c == nil || c.Data == nil {
			continue
		}
		cluster := RenderCluster{ID: c.Data.CitationID, NoteIndex: c.NoteIndex}
		for i := range c.Data.CitationItems {
			ci := &c.Data.CitationItems[i]
			id := sessionIDString(ci.ID)
			if id == "" {
				continue
			}
			cluster.Items = append(cluster.Items, RenderItem{
				ID:             id,
				Locator:        ci.Locator,
				Label:          ci.Label,
				Prefix:         ci.Prefix,
				Suffix:         ci.Suffix,
				SuppressAuthor: ci.SuppressAuthor,
				AuthorOnly:     ci.AuthorOnly,
			})
			if !seen[id] {
				seen[id] = true
				if it := s.items[id]; it != nil && it.CSL != nil {
					req.Items = append(req.Items, it.CSL)
				} else if len(ci.ItemData) > 0 {
					req.Items = append(req.Items, sessionCSLWithID(ci.ItemData, id))
				}
			}
		}
		req.Clusters = append(req.Clusters, cluster)
	}
	if withBibliography {
		req.Uncited = append([]string(nil), s.bibUncited...)
	}
	return req
}

func (s *Session) updateCitationField(c *SessionCitation, text string, forceCitations int, ignoreChanges bool) error {
	if c == nil || c.Data == nil || c.Field == nil {
		return nil
	}
	props := &c.Data.Properties
	formatted := props.Custom
	if formatted == "" {
		formatted = text
	}
	if !props.DontUpdate {
		current, err := c.Field.Text()
		if err != nil {
			return err
		}
		plainChanged := props.PlainCitation != "" && current != props.PlainCitation
		if plainChanged && !ignoreChanges {
			if err := c.Field.Select(); err != nil {
				return err
			}
			keep, err := s.DisplayAlert(
				fmt.Sprintf(sessionChangedText, props.PlainCitation, current),
				DialogIconCaution, DialogButtonsYesNo)
			if err != nil {
				return err
			}
			if keep {
				props.DontUpdate = true
			}
		}
		needText := forceCitations == ForceCitationsResetText
		if !needText {
			needText = (formatted != "" && props.FormattedCitation != formatted) || plainChanged
		}
		if needText && !props.DontUpdate && formatted != "" {
			wasDelayed := strings.Contains(props.FormattedCitation, sessionDelayedStyle)
			if wasDelayed {
				_, err = s.writeFieldText(c.Field, sessionDelayedClear+"{"+formatted+"}")
			} else {
				_, err = s.writeFieldText(c.Field, formatted)
			}
			if err != nil {
				return err
			}
			props.FormattedCitation = formatted
			plain, err := c.Field.Text()
			if err != nil {
				return err
			}
			props.PlainCitation = plain
		}
	}
	return s.writeCitationCode(c)
}

func (s *Session) writeCitationCode(c *SessionCitation) error {
	if c == nil || c.Data == nil || c.Field == nil {
		return nil
	}
	code, err := EncodeCitation(c.Data)
	if err != nil {
		return err
	}
	if code == c.origCode {
		return nil
	}
	if err := c.Field.SetCode(code); err != nil {
		return err
	}
	c.origCode = code
	return nil
}

func (s *Session) writeFieldText(f Field, text string) (bool, error) {
	isRich := false
	if strings.Contains(text, "\\") {
		if !strings.HasPrefix(text, "{\\rtf") {
			text = "{\\rtf " + text + "}"
		}
		isRich = true
	}
	if err := f.SetText(text, isRich); err != nil {
		return isRich, err
	}
	return isRich, nil
}

func (s *Session) updateBibliographyField(b *SessionBibliography, force bool, res *RenderResult) error {
	if b == nil || b.Field == nil {
		return nil
	}
	if b.Data != nil {
		code, err := EncodeBibliography(b.Data)
		if err != nil {
			return err
		}
		if force || code != b.origCode {
			if err := b.Field.SetCode(code); err != nil {
				return err
			}
			b.origCode = code
		}
	}
	var bib *RenderedBibliography
	if res != nil {
		bib = res.Bibliography
	}
	text := s.bibliographyText(bib)
	if bib != nil && !s.Data.BibSet {
		if err := s.doc.SetBibliographyStyle(sessionBibliographyStyle(bib.Params)); err != nil {
			return err
		}
		s.Data.BibSet = true
	}
	if text == "" {
		text = sessionEmptyBibText
	}
	_, err := s.writeFieldText(b.Field, text)
	return err
}

func (s *Session) bibliographyText(bib *RenderedBibliography) string {
	if bib == nil {
		return ""
	}
	omitted := map[string]bool{}
	for _, id := range s.bibOmitted {
		omitted[id] = true
	}
	entries := make([]string, 0, len(bib.Entries))
	for _, e := range bib.Entries {
		if omitted[e.ID] {
			continue
		}
		text := e.Text
		if custom, ok := s.bibCustom[e.ID]; ok && custom != "" {
			text = custom
		}
		entries = append(entries, text)
	}
	start := sessionParamString(bib.Params, "bibstart")
	end := sessionParamString(bib.Params, "bibend")
	if start == "" && end == "" && len(entries) == 0 {
		return ""
	}
	return start + strings.Join(entries, "\\\r\n") + "\\\r\n" + end
}

func (s *Session) writeDocumentData() error {
	if s.Data == nil {
		return nil
	}
	out, err := s.Data.Serialize()
	if err != nil {
		return err
	}
	current, err := s.doc.DocumentData()
	if err != nil {
		return err
	}
	if strings.TrimSpace(current) == out {
		return nil
	}
	return s.doc.SetDocumentData(out)
}

func (s *Session) WriteDelayedCitation(ctx context.Context, c *SessionCitation) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	if c == nil || c.Data == nil || c.Field == nil {
		return nil
	}
	text := c.Data.Properties.Custom
	if text == "" {
		res, err := s.render(ctx, []*SessionCitation{c}, false)
		if err != nil {
			return err
		}
		text = res.Clusters[c.Data.CitationID]
	}
	text = sessionDelayedStyle + "{" + text + "}"
	if !c.Data.Properties.DontUpdate {
		if _, err := s.writeFieldText(c.Field, text); err != nil {
			return err
		}
		c.Data.Properties.FormattedCitation = text
		plain, err := c.Field.Text()
		if err != nil {
			return err
		}
		c.Data.Properties.PlainCitation = plain
	}
	if err := s.writeCitationCode(c); err != nil {
		return err
	}
	if s.citationByIndex[c.index] != c {
		s.AddPendingCitation(c)
	}
	return nil
}

func (s *Session) SetBibliographyEdit(b *SessionBibliography) ([]BibEditEntry, func([]BibEditEntry) error, error) {
	if b == nil || b.Field == nil {
		return nil, nil, errors.New("wordint: 参考文献字段为空")
	}
	ctx := context.Background()
	if !s.loaded {
		if err := s.UpdateFromDocument(ctx, ForceCitationsFalse); err != nil {
			return nil, nil, err
		}
	}
	bib, err := s.renderBibliography(ctx)
	if err != nil {
		return nil, nil, err
	}
	omitted := map[string]bool{}
	for _, id := range s.bibOmitted {
		omitted[id] = true
	}
	entries := make([]BibEditEntry, 0, len(bib.Entries))
	if bib != nil {
		for _, e := range bib.Entries {
			entries = append(entries, BibEditEntry{
				ID:      e.ID,
				Text:    e.Text,
				Custom:  s.bibCustom[e.ID],
				Omitted: omitted[e.ID],
			})
		}
	}
	apply := func(list []BibEditEntry) error {
		return s.applyBibliographyEdit(ctx, b, list)
	}
	return entries, apply, nil
}

func (s *Session) renderBibliography(ctx context.Context) (*RenderedBibliography, error) {
	res, err := s.render(ctx, s.citations, true)
	if err != nil {
		return nil, err
	}
	return res.Bibliography, nil
}

func (s *Session) applyBibliographyEdit(ctx context.Context, b *SessionBibliography, list []BibEditEntry) error {
	cited := map[string]bool{}
	for _, c := range s.citations {
		if c == nil || c.Data == nil {
			continue
		}
		for i := range c.Data.CitationItems {
			cited[sessionIDString(c.Data.CitationItems[i].ID)] = true
		}
	}
	data := b.Data
	if data == nil {
		data = &BibliographyData{}
		b.Data = data
	}
	data.Uncited = nil
	data.Omitted = nil
	data.Custom = nil
	uncitedIDs := make([]string, 0, len(list))
	omittedIDs := make([]string, 0, len(list))
	custom := map[string]string{}
	seen := map[string]bool{}
	for _, e := range list {
		if e.ID == "" || seen[e.ID] {
			continue
		}
		seen[e.ID] = true
		uris, err := s.entryURIs(ctx, e.ID)
		if err != nil {
			return err
		}
		if len(uris) == 0 {
			continue
		}
		if cited[e.ID] {
			if e.Omitted {
				data.Omitted = append(data.Omitted, uris)
				omittedIDs = append(omittedIDs, e.ID)
				continue
			}
		} else {
			data.Uncited = append(data.Uncited, uris)
			uncitedIDs = append(uncitedIDs, e.ID)
		}
		if e.Custom != "" {
			data.Custom = append(data.Custom, []any{uris, e.Custom})
			custom[e.ID] = e.Custom
		}
	}
	s.bibUncited = uncitedIDs
	s.bibOmitted = omittedIDs
	s.bibCustom = custom
	code, err := EncodeBibliography(data)
	if err != nil {
		return err
	}
	if err := b.Field.SetCode(code); err != nil {
		return err
	}
	b.origCode = code
	res, err := s.renderBibliography(ctx)
	if err != nil {
		return err
	}
	if err := s.updateBibliographyField(b, false, &RenderResult{Bibliography: res}); err != nil {
		return err
	}
	return s.writeDocumentData()
}

func (s *Session) entryURIs(ctx context.Context, id string) ([]string, error) {
	if it := s.items[id]; it != nil && len(it.URIs) > 0 {
		return append([]string(nil), it.URIs...), nil
	}
	if n, err := strconv.ParseInt(id, 10, 64); err == nil && s.deps.Library != nil {
		it, err := s.deps.Library.ItemByID(ctx, n)
		if err != nil && ctx.Err() != nil {
			return nil, err
		}
		if it != nil {
			s.items[id] = &Item{ID: it.ID, Key: it.Key, URIs: it.URIs, CSL: sessionCSLWithID(it.CSL, id)}
			return append([]string(nil), it.URIs...), nil
		}
	}
	return nil, nil
}
