//go:build mygo_v0_pending

package app

import (
	"fmt"
	"strconv"
	"strings"

	"gotero/internal/xpi"
)

type xrenderKind int

const (
	xrenderContainer xrenderKind = iota
	xrenderRow
	xrenderGroupbox
	xrenderCaption
	xrenderLabel
	xrenderLink
	xrenderCheckbox
	xrenderRadio
	xrenderRadioGroup
	xrenderSelect
	xrenderText
	xrenderTextArea
	xrenderButton
	xrenderTable
	xrenderList
	xrenderSeparator
	xrenderSpacer
	xrenderSkip
	xrenderUnsupported
)

var (
	xrenderContainerTags = map[string]bool{
		"vbox": true, "box": true, "div": true, "section": true, "form": true,
		"fieldset": true, "tabbox": true, "tabpanels": true, "tabpanel": true,
		"deck": true, "main": true, "article": true, "ul": true, "ol": true, "li": true,
	}
	xrenderRowTags     = map[string]bool{"hbox": true, "toolbar": true, "row": true, "nav": true}
	xrenderCaptionTags = map[string]bool{
		"caption": true, "legend": true, "h1": true, "h2": true,
		"h3": true, "h4": true, "h5": true, "h6": true,
	}
	xrenderLabelTags = map[string]bool{
		"label": true, "description": true, "span": true, "p": true,
		"text": true, "strong": true, "em": true, "small": true,
	}
	xrenderSkipTags        = map[string]bool{"img": true, "image": true, "br": true}
	xrenderUnsupportedTags = map[string]bool{
		"browser": true, "iframe": true, "webview": true, "canvas": true,
		"video": true, "editor": true, "tree": true,
	}
	xrenderTitleTags = map[string]bool{
		"caption": true, "label": true, "legend": true,
		"h1": true, "h2": true, "h3": true, "h4": true, "h5": true, "h6": true,
	}
)

func xrenderKindOf(n *xpi.ViewNode) xrenderKind {
	if n == nil {
		return xrenderSkip
	}
	tag := strings.ToLower(strings.TrimSpace(n.Tag))
	switch {
	case tag == "groupbox":
		return xrenderGroupbox
	case xrenderRowTags[tag]:
		return xrenderRow
	case xrenderContainerTags[tag]:
		return xrenderContainer
	case tag == "input":
		switch n.Attrs["type"] {
		case "checkbox":
			return xrenderCheckbox
		case "radio":
			return xrenderRadio
		}
		return xrenderText
	case tag == "textarea":
		return xrenderTextArea
	case tag == "textbox":
		if xrenderIsTrue(n.Attrs["multiline"]) {
			return xrenderTextArea
		}
		return xrenderText
	case tag == "radiogroup":
		return xrenderRadioGroup
	case tag == "menulist" || tag == "select":
		return xrenderSelect
	case tag == "checkbox":
		return xrenderCheckbox
	case tag == "button" || tag == "toolbarbutton":
		return xrenderButton
	case tag == "table":
		return xrenderTable
	case tag == "listbox" || tag == "richlistbox":
		return xrenderList
	case tag == "separator" || tag == "hr":
		return xrenderSeparator
	case tag == "spacer":
		return xrenderSpacer
	case xrenderCaptionTags[tag]:
		return xrenderCaption
	case tag == "a":
		return xrenderLink
	case xrenderLabelTags[tag]:
		return xrenderLabel
	case xrenderSkipTags[tag]:
		return xrenderSkip
	case xrenderUnsupportedTags[tag]:
		return xrenderUnsupported
	}
	return xrenderContainer
}

func xrenderKnownContainerTag(tag string) bool {
	return xrenderContainerTags[strings.ToLower(strings.TrimSpace(tag))]
}

func xrenderIsTitleTag(tag string) bool {
	return xrenderTitleTags[strings.ToLower(strings.TrimSpace(tag))]
}

func xrenderIsTrue(s string) bool {
	switch strings.ToLower(strings.TrimSpace(s)) {
	case "true", "1", "yes", "on":
		return true
	}
	return false
}

func xrenderHasClass(n *xpi.ViewNode, class string) bool {
	if n == nil {
		return false
	}
	for _, f := range strings.Fields(n.Attrs["class"]) {
		if f == class {
			return true
		}
	}
	return false
}

func xrenderWalk(n *xpi.ViewNode, fn func(*xpi.ViewNode)) {
	if n == nil {
		return
	}
	fn(n)
	for i := range n.Children {
		xrenderWalk(&n.Children[i], fn)
	}
}

func xrenderWalkChildren(n *xpi.ViewNode, fn func(*xpi.ViewNode)) {
	if n == nil {
		return
	}
	for i := range n.Children {
		xrenderWalk(&n.Children[i], fn)
	}
}

func xrenderVisibleKids(n *xpi.ViewNode) []*xpi.ViewNode {
	if n == nil {
		return nil
	}
	out := make([]*xpi.ViewNode, 0, len(n.Children))
	for i := range n.Children {
		c := &n.Children[i]
		if c.Hidden {
			continue
		}
		out = append(out, c)
	}
	return out
}

func xrenderValues(n *xpi.ViewNode) map[int]string {
	out := map[int]string{}
	xrenderWalk(n, func(c *xpi.ViewNode) {
		out[c.ID] = c.Value
	})
	return out
}

func xrenderCountUnsupported(n *xpi.ViewNode) int {
	if n == nil || n.Hidden {
		return 0
	}
	count := 0
	if xrenderKindOf(n) == xrenderUnsupported {
		count++
	}
	for i := range n.Children {
		count += xrenderCountUnsupported(&n.Children[i])
	}
	return count
}

func xrenderNodeKey(id int) string {
	return "xv" + strconv.Itoa(id)
}

func xrenderNodeKeyPart(n *xpi.ViewNode, part string) string {
	if n == nil {
		return "xv" + part
	}
	return xrenderNodeKey(n.ID) + part
}

func xrenderOptionText(n *xpi.ViewNode) string {
	if n == nil {
		return ""
	}
	for _, s := range []string{n.Attrs["label"], n.Text, n.Value} {
		if s = strings.TrimSpace(s); s != "" {
			return s
		}
	}
	return ""
}

func xrenderLabelTake(values ...string) string {
	for _, s := range values {
		if s = strings.TrimSpace(s); s != "" {
			return s
		}
	}
	return ""
}

func xrenderDuplicateSuffix(base string, n int) string {
	if n <= 0 {
		return base
	}
	return fmt.Sprintf("%s (%d)", base, n+1)
}
