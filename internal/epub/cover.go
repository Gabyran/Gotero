package epub

import (
	"fmt"
	"net/http"
	"strings"

	"golang.org/x/net/html"
)

func (b *Book) Cover() ([]byte, string, error) {
	if b.encrypted {
		return nil, "", ErrEncrypted
	}
	href := b.coverHref
	if href == "" {
		if len(b.spine) == 0 {
			return nil, "", fmt.Errorf("%w: cover", ErrNotFound)
		}
		href = b.firstChapterImage(0)
		if href == "" {
			return nil, "", fmt.Errorf("%w: cover", ErrNotFound)
		}
	}
	data, err := b.ReadFile(href)
	if err != nil {
		return nil, "", err
	}
	return data, b.mediaTypeFor(href, data), nil
}

func (b *Book) firstChapterImage(index int) string {
	if index < 0 || index >= len(b.spine) {
		return ""
	}
	doc, err := b.Document(index)
	if err != nil {
		return ""
	}
	src := firstImageSource(doc)
	if src == "" {
		return ""
	}
	return b.Resolve(b.spine[index].Href, src)
}

func firstImageSource(n *html.Node) string {
	if n.Type == html.ElementNode {
		switch n.Data {
		case "img":
			if src := attrValue(n, "src"); src != "" {
				return src
			}
		case "image":
			if src := attrValue(n, "xlink:href"); src != "" {
				return src
			}
			if src := attrValue(n, "href"); src != "" {
				return src
			}
		}
	}
	for c := n.FirstChild; c != nil; c = c.NextSibling {
		if src := firstImageSource(c); src != "" {
			return src
		}
	}
	return ""
}

func (b *Book) mediaTypeFor(href string, data []byte) string {
	p, _ := splitFragment(href)
	want := strings.ToLower(cleanPath(decodeHref(p)))
	for _, item := range b.manifest {
		if item.MediaType != "" && strings.ToLower(item.Href) == want {
			return item.MediaType
		}
	}
	if len(data) > 0 {
		return strings.TrimSpace(strings.SplitN(http.DetectContentType(data), ";", 2)[0])
	}
	return ""
}
