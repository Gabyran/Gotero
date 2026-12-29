package translate

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"unicode/utf8"

	"golang.org/x/text/encoding/htmlindex"
)

const (
	methodImport   = "importData"
	methodExport   = "exportItems"
	methodLookup   = "lookup"
	methodDetect   = "detect"
	methodIdentify = "parseIdentifier"
)

type Translator interface {
	Import(ctx context.Context, data []byte, opts ImportOptions) (*ImportResult, error)
	Export(ctx context.Context, items []Item, opts ExportOptions) (*ExportResult, error)
	Lookup(ctx context.Context, identifier string) (*LookupResult, error)
}

type Service struct {
	bridge Bridge
}

func NewService(bridge Bridge) *Service {
	return &Service{bridge: bridge}
}

func (s *Service) bridgeCall(ctx context.Context, method string, params any, out any) error {
	if s == nil || s.bridge == nil {
		return errors.New("translate: no bridge configured")
	}
	return s.bridge.Call(ctx, method, params, out)
}

type importParams struct {
	Text              string `json:"text"`
	TranslatorID      string `json:"translatorID,omitempty"`
	Filename          string `json:"filename,omitempty"`
	KeepCitationKeys  bool   `json:"keepCitationKeys,omitempty"`
	KeepUnknownFields bool   `json:"keepUnknownFields,omitempty"`
}

func (s *Service) Import(ctx context.Context, data []byte, opts ImportOptions) (*ImportResult, error) {
	return s.ImportString(ctx, DecodeText(data), opts)
}

func (s *Service) ImportString(ctx context.Context, text string, opts ImportOptions) (*ImportResult, error) {
	params := importParams{Text: text, TranslatorID: opts.TranslatorID, Filename: opts.Filename, KeepCitationKeys: opts.KeepCitationKeys, KeepUnknownFields: opts.KeepUnknownFields}
	var result ImportResult
	if err := s.bridgeCall(ctx, methodImport, params, &result); err != nil {
		return nil, translateError(err)
	}
	return &result, nil
}

func (s *Service) Detect(ctx context.Context, data []byte) ([]Ref, error) {
	params := importParams{Text: DecodeText(data)}
	var refs []Ref
	if err := s.bridgeCall(ctx, methodDetect, params, &refs); err != nil {
		return nil, translateError(err)
	}
	return refs, nil
}

type exportParams struct {
	Items          []Item         `json:"items"`
	TranslatorID   string         `json:"translatorID"`
	DisplayOptions map[string]any `json:"displayOptions,omitempty"`
	Collections    []Collection   `json:"collections,omitempty"`
}

type exportPayload struct {
	Data       string `json:"data"`
	Translator *Ref   `json:"translator"`
}

func (s *Service) Export(ctx context.Context, items []Item, opts ExportOptions) (*ExportResult, error) {
	if opts.TranslatorID == "" {
		return nil, fmt.Errorf("%w: translator id is required", ErrUnknownTranslator)
	}
	params := exportParams{Items: items, TranslatorID: opts.TranslatorID, DisplayOptions: opts.DisplayOptions, Collections: opts.Collections}
	var payload exportPayload
	if err := s.bridgeCall(ctx, methodExport, params, &payload); err != nil {
		return nil, translateError(err)
	}
	return &ExportResult{Data: []byte(payload.Data), Translator: payload.Translator}, nil
}

func (s *Service) Lookup(ctx context.Context, identifier string) (*LookupResult, error) {
	params := struct {
		Identifier string `json:"identifier"`
	}{Identifier: identifier}
	var result LookupResult
	if err := s.bridgeCall(ctx, methodLookup, params, &result); err != nil {
		return nil, translateError(err)
	}
	return &result, nil
}

func (s *Service) Identify(ctx context.Context, text string) (map[string]string, error) {
	params := struct {
		Text string `json:"text"`
	}{Text: text}
	var out map[string]string
	if err := s.bridgeCall(ctx, methodIdentify, params, &out); err != nil {
		return nil, translateError(err)
	}
	if len(out) == 0 {
		return nil, ErrNoIdentifier
	}
	return out, nil
}

func translateError(err error) error {
	message := err.Error()
	switch {
	case strings.Contains(message, "NO_TRANSLATOR"):
		return ErrNoTranslator
	case strings.Contains(message, "NO_IDENTIFIER"):
		return ErrNoIdentifier
	case strings.Contains(message, "Unknown translator"):
		return fmt.Errorf("%w: %s", ErrUnknownTranslator, message)
	}
	return err
}

func DecodeText(data []byte) string {
	data = []byte(strings.TrimPrefix(string(data), "\ufeff"))
	if utf8.Valid(data) {
		return string(data)
	}
	for _, label := range []string{"windows-1252", "iso-8859-1"} {
		enc, err := htmlindex.Get(label)
		if err != nil || enc == nil {
			continue
		}
		out, err := enc.NewDecoder().Bytes(data)
		if err == nil {
			return string(out)
		}
	}
	return string(data)
}
