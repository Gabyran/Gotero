package mets

import (
	"context"
	"encoding/base64"
	"errors"
	"strings"

	"gotero/internal/translate/native"
	"gotero/internal/translate/native/formats/mab2"
	"gotero/internal/translate/native/formats/marc"
)

const formatID = "5c6895a1-b6a9-4939-9c65-43f8ae0ef096"

var ParseMODS func(text string) ([]map[string]any, error)

func init() {
	native.Register(native.Format{
		ID:       formatID,
		Label:    "METS",
		Target:   "xml",
		Priority: 100,
		Detect:   detect,
		Import:   importData,
	})
}

func detect(text string) bool {
	checked := 0
	for _, line := range strings.Split(text, "\n") {
		line = strings.TrimSuffix(line, "\r")
		if line == "" {
			continue
		}
		if strings.Contains(line, "<mets") {
			return true
		}
		checked++
		if checked > 8 {
			return false
		}
	}
	return false
}

type attachment struct {
	title    string
	mimeType string
	url      string
}

func createAttachments(mets *node) []attachment {
	attachments := []attachment{}
	for _, file := range mets.selectChain("fileSec file") {
		if len(attachments) >= 5 {
			return []attachment{}
		}
		mimeType := file.attr("MIMETYPE")
		locators := file.selectChain("FLocat", "[@LOCTYPE=\"URL\"]")
		if len(locators) == 0 {
			continue
		}
		url := locators[0].attr("xlink:href")
		if url == "" {
			continue
		}
		if mimeType == "" {
			continue
		}
		title := "Attachment"
		switch {
		case mimeType == "application/pdf":
			title = "PDF"
		case strings.HasPrefix(mimeType, "audio/"):
			title = "Audio"
		case strings.HasPrefix(mimeType, "video/"):
			title = "Video"
		case strings.HasPrefix(mimeType, "image/"):
			title = "Image"
		}
		attachments = append(attachments, attachment{title: title, mimeType: mimeType, url: url})
	}
	return attachments
}

func extractData(mdWrap *node) string {
	for _, child := range mdWrap.children {
		if strings.HasSuffix(child.name, "xmlData") {
			return child.innerXML()
		}
		if strings.HasSuffix(child.name, "binData") {
			return decodeBase64(child.innerXML())
		}
	}
	return mdWrap.innerXML()
}

func decodeBase64(value string) string {
	raw, err := base64.StdEncoding.DecodeString(strings.TrimSpace(value))
	if err != nil {
		return value
	}
	return string(raw)
}

func countFields(item map[string]any) int {
	count := 0
	for name, value := range item {
		if name == "itemType" {
			continue
		}
		if text, ok := value.(string); ok && text != "" {
			count++
		}
	}
	return count
}

func importMARC(data string) []map[string]any {
	if items, err := marc.ParseMARCXML(data); err == nil && len(items) > 0 {
		return items
	}
	if items := marc.Parse(data); len(items) > 0 {
		return items
	}
	return mab2.Parse(data)
}

func importData(_ context.Context, in native.ImportInput) (*native.ImportOutput, error) {
	doc, err := parseXML(in.Text)
	if err != nil {
		return nil, err
	}
	items := []map[string]any{}
	for _, mets := range doc.descendantsLocal("mets") {
		attachments := createAttachments(mets)
		for _, dmd := range mets.descendantsLocal("dmdSec") {
			mdWraps := dmd.descendantsLocal("mdWrap")
			if len(mdWraps) == 0 {
				continue
			}
			mdType := mdWraps[0].attr("MDTYPE")
			data := extractData(mdWraps[0])
			switch mdType {
			case "MARC":
				for _, item := range importMARC(data) {
					if finished, ok := finishItem(item, attachments); ok {
						items = append(items, finished)
					}
				}
			case "MODS":
				if ParseMODS == nil {
					continue
				}
				modsItems, err := ParseMODS(data)
				if err != nil {
					return nil, err
				}
				for _, item := range modsItems {
					delete(item, "callNumber")
					if finished, ok := finishItem(item, attachments); ok {
						items = append(items, finished)
					}
				}
			case "OTHER":
				continue
			default:
				return nil, errors.New("Unsupported metadata type: " + mdType)
			}
		}
	}
	its, atts := native.APIJSONAllWithAttachments(items)
	return &native.ImportOutput{Items: its, Attachments: atts}, nil
}

func finishItem(item map[string]any, attachments []attachment) (map[string]any, bool) {
	if countFields(item) <= 1 {
		return nil, false
	}
	applyAttachments(item, attachments)
	if language, _ := item["language"].(string); language == "zxx" {
		delete(item, "language")
	}
	return item, true
}

func applyAttachments(item map[string]any, attachments []attachment) {
	if len(attachments) == 0 {
		return
	}
	list, _ := item["attachments"].([]any)
	for _, a := range attachments {
		list = append(list, map[string]any{"title": a.title, "mimeType": a.mimeType, "url": a.url})
	}
	item["attachments"] = list
}
