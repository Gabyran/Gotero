package webcapture

import (
	"context"
	"errors"
	"net/http"
	"strings"
	"testing"
	"time"

	"gotero/internal/connector"
	"gotero/internal/translate"
	"gotero/internal/translate/native"
	_ "gotero/internal/translate/native/all"
)

func fixedNow() time.Time {
	return time.Date(2026, 12, 2, 8, 0, 0, 0, time.UTC)
}

func TestCaptureJournalArticleWithHighwireAndLookup(t *testing.T) {
	html := `<!DOCTYPE html>
<html lang="en">
<head>
  <title>Attention Is All You Need | Journal of AI</title>
  <link rel="canonical" href="/articles/10.1234/jai.2023.101">
  <meta name="citation_title" content="Attention Is All You Need">
  <meta name="citation_author" content="Vaswani, Ashish">
  <meta name="citation_author" content="Noam Shazeer">
  <meta name="citation_publication_date" content="2023/06/15">
  <meta name="citation_journal_title" content="Journal of Artificial Intelligence">
  <meta name="citation_volume" content="42">
  <meta name="citation_issue" content="3">
  <meta name="citation_firstpage" content="101">
  <meta name="citation_lastpage" content="115">
  <meta name="citation_doi" content="10.1234/jai.2023.101">
  <meta name="citation_keywords" content="transformers, deep learning; attention">
</head>
<body><p>Full text article.</p></body>
</html>`

	var lookedUp string
	cap := New(LookupFunc(func(_ context.Context, id string) ([]connector.ItemData, error) {
		lookedUp = id
		d := connector.ItemData{
			ItemType: "journalArticle",
			Title:    "Attention Is All You Need",
		}
		d.SetField("abstractNote", "Enriched abstract from Crossref.")
		d.SetField("ISSN", "1234-5678")
		d.SetField("publisher", "AI Press")
		return []connector.ItemData{d}, nil
	}))
	cap.Now = fixedNow

	item, err := cap.Capture(context.Background(), "https://journal.example.org/view/101", html)
	if err != nil {
		t.Fatalf("Capture failed: %v", err)
	}
	if lookedUp != "10.1234/jai.2023.101" {
		t.Fatalf("lookedUp = %q, want DOI", lookedUp)
	}
	if item.ItemType != "journalArticle" {
		t.Fatalf("ItemType = %q, want journalArticle", item.ItemType)
	}
	if item.Title != "Attention Is All You Need" {
		t.Fatalf("Title = %q", item.Title)
	}
	if item.URL != "https://journal.example.org/articles/10.1234/jai.2023.101" {
		t.Fatalf("URL = %q, want resolved canonical URL", item.URL)
	}
	if len(item.Creators) != 2 {
		t.Fatalf("Creators = %+v", item.Creators)
	}
	if item.Creators[0].FirstName != "Ashish" || item.Creators[0].LastName != "Vaswani" {
		t.Fatalf("creator[0] = %+v", item.Creators[0])
	}
	if item.Creators[1].FirstName != "Noam" || item.Creators[1].LastName != "Shazeer" {
		t.Fatalf("creator[1] = %+v", item.Creators[1])
	}
	if item.Field("publicationTitle") != "Journal of Artificial Intelligence" {
		t.Fatalf("publicationTitle = %q", item.Field("publicationTitle"))
	}
	if item.Field("volume") != "42" || item.Field("issue") != "3" || item.Field("pages") != "101-115" {
		t.Fatalf("bib fields = vol:%q iss:%q pages:%q", item.Field("volume"), item.Field("issue"), item.Field("pages"))
	}
	if item.Field("date") != "2023-06-15" {
		t.Fatalf("date = %q", item.Field("date"))
	}
	if item.Field("DOI") != "10.1234/jai.2023.101" {
		t.Fatalf("DOI = %q", item.Field("DOI"))
	}
	if item.Field("abstractNote") != "Enriched abstract from Crossref." {
		t.Fatalf("abstractNote = %q", item.Field("abstractNote"))
	}
	if item.Field("ISSN") != "1234-5678" || item.Field("publisher") != "AI Press" {
		t.Fatalf("enriched fields missing: ISSN=%q pub=%q", item.Field("ISSN"), item.Field("publisher"))
	}
	if len(item.Tags) != 3 {
		t.Fatalf("Tags = %+v", item.Tags)
	}
}

func TestCaptureArXivPage(t *testing.T) {
	html := `<!DOCTYPE html>
<html>
<head>
  <title>[2301.12345] Efficient Go Parsers</title>
  <meta name="citation_title" content="Efficient Go Parsers">
  <meta name="citation_author" content="Ada Lovelace">
  <meta name="citation_date" content="2023/01/29">
  <meta name="citation_arxiv_id" content="2301.12345">
  <meta name="citation_abstract" content="We study fast parsers in Go.">
</head>
<body>
  <div class="subheader">arXiv:2301.12345v2 [cs.PL]</div>
</body>
</html>`

	var lookedUp string
	cap := New(LookupFunc(func(_ context.Context, id string) ([]connector.ItemData, error) {
		lookedUp = id
		d := connector.ItemData{
			ItemType: "preprint",
			Title:    "Efficient Go Parsers",
			Tags:     []connector.Tag{{Tag: "Programming Languages", Type: 1}},
		}
		d.SetField("repository", "arXiv")
		d.SetField("archiveID", "arXiv:2301.12345")
		return []connector.ItemData{d}, nil
	}))
	cap.Now = fixedNow

	item, err := cap.Capture(context.Background(), "https://arxiv.org/abs/2301.12345v2", html)
	if err != nil {
		t.Fatalf("Capture failed: %v", err)
	}
	if lookedUp != "arXiv:2301.12345" {
		t.Fatalf("lookedUp = %q, want arXiv:2301.12345", lookedUp)
	}
	if item.ItemType != "preprint" {
		t.Fatalf("ItemType = %q, want preprint", item.ItemType)
	}
	if item.Field("repository") != "arXiv" || item.Field("archiveID") != "arXiv:2301.12345" {
		t.Fatalf("repository=%q archiveID=%q", item.Field("repository"), item.Field("archiveID"))
	}
	if item.Field("abstractNote") != "We study fast parsers in Go." {
		t.Fatalf("abstractNote = %q", item.Field("abstractNote"))
	}
	if len(item.Tags) != 1 || item.Tags[0].Tag != "Programming Languages" {
		t.Fatalf("Tags = %+v", item.Tags)
	}
}

func TestCaptureChineseWebpage(t *testing.T) {
	html := `<!DOCTYPE html>
<html lang="zh-CN">
<head>
  <meta charset="utf-8">
  <title>大语言模型在古籍整理中的应用研究 - 中文信息学报</title>
  <meta property="og:title" content="大语言模型在古籍整理中的应用研究">
  <meta property="og:site_name" content="中文学术期刊网">
  <meta property="og:type" content="article">
  <meta name="description" content="本文探讨了大语言模型在中文古籍标点与实体识别中的表现。">
  <meta name="author" content="张三">
  <meta name="author" content="李四">
  <meta name="keywords" content="大语言模型；古籍整理、实体识别">
  <meta name="DC.date" content="2025-05-10">
  <meta name="DC.source" content="中文信息学报">
</head>
<body>
  <article>
    <p>DOI: 10.3969/j.issn.1003-0077.2025.05.001</p>
  </article>
</body>
</html>`

	cap := New(nil)
	cap.Now = fixedNow

	item, err := cap.Capture(context.Background(), "https://example.cn/article/202505", html)
	if err != nil {
		t.Fatalf("Capture failed: %v", err)
	}
	if item.ItemType != "journalArticle" {
		t.Fatalf("ItemType = %q, want journalArticle", item.ItemType)
	}
	if item.Title != "大语言模型在古籍整理中的应用研究" {
		t.Fatalf("Title = %q", item.Title)
	}
	if item.Field("language") != "zh-CN" {
		t.Fatalf("language = %q, want zh-CN", item.Field("language"))
	}
	if item.Field("DOI") != "10.3969/j.issn.1003-0077.2025.05.001" {
		t.Fatalf("DOI = %q", item.Field("DOI"))
	}
	if item.Field("publicationTitle") != "中文信息学报" {
		t.Fatalf("publicationTitle = %q", item.Field("publicationTitle"))
	}
	if len(item.Creators) != 2 || item.Creators[0].Name != "张三" || item.Creators[1].Name != "李四" {
		t.Fatalf("Creators = %+v", item.Creators)
	}
	if len(item.Tags) != 3 || item.Tags[0].Tag != "大语言模型" || item.Tags[2].Tag != "实体识别" {
		t.Fatalf("Tags = %+v", item.Tags)
	}
}

func TestCaptureFallbackMinimalMetadata(t *testing.T) {
	html := `<!DOCTYPE html>
<html>
<head><title>   Quick   Reference   Notes  </title></head>
<body><p>Just a plain page with numbers 12345678 that are not a PMID.</p></body>
</html>`

	cap := New(nil)
	cap.Now = fixedNow

	item, err := cap.Capture(context.Background(), "https://notes.example.com/page", html)
	if err != nil {
		t.Fatalf("Capture failed: %v", err)
	}
	if item.ItemType != "webpage" {
		t.Fatalf("ItemType = %q, want webpage", item.ItemType)
	}
	if item.Title != "Quick Reference Notes" {
		t.Fatalf("Title = %q", item.Title)
	}
	if item.URL != "https://notes.example.com/page" {
		t.Fatalf("URL = %q", item.URL)
	}
	if item.Field("PMID") != "" {
		t.Fatalf("unexpected PMID = %q", item.Field("PMID"))
	}
	if item.AccessDate != "2026-12-02 08:00:00" {
		t.Fatalf("AccessDate = %q", item.AccessDate)
	}

	// Completely empty HTML falls back to page URL as title.
	emptyItem, err := cap.Capture(context.Background(), "https://empty.example.com/x", "")
	if err != nil {
		t.Fatalf("Capture empty failed: %v", err)
	}
	if emptyItem.Title != "https://empty.example.com/x" || emptyItem.ItemType != "webpage" {
		t.Fatalf("emptyItem = %+v", emptyItem)
	}
}

func TestCaptureJSONLDGraphBookAndDublinCore(t *testing.T) {
	html := `<!DOCTYPE html>
<html>
<head>
  <title>Ignored Title</title>
  <script type="application/ld+json">
  {
    "@context": "https://schema.org",
    "@graph": [
      {
        "@type": "Book",
        "name": "The Go Programming Language",
        "author": [
          {"@type": "Person", "givenName": "Alan A. A.", "familyName": "Donovan"},
          {"@type": "Person", "name": "Brian W. Kernighan"}
        ],
        "isbn": "978-0-13-419044-0",
        "datePublished": "2015-10-26",
        "publisher": {"@type": "Organization", "name": "Addison-Wesley"},
        "inLanguage": "en",
        "keywords": "Go, Systems Programming"
      }
    ]
  }
  </script>
</head>
<body></body>
</html>`

	item, ids, err := Extract("https://books.example.com/go", html)
	if err != nil {
		t.Fatalf("Extract failed: %v", err)
	}
	if ids.ISBN != "9780134190440" {
		t.Fatalf("ISBN = %q, want 9780134190440", ids.ISBN)
	}
	if item.ItemType != "book" {
		t.Fatalf("ItemType = %q, want book", item.ItemType)
	}
	if item.Title != "The Go Programming Language" {
		t.Fatalf("Title = %q", item.Title)
	}
	if len(item.Creators) != 2 || item.Creators[0].LastName != "Donovan" || item.Creators[1].LastName != "Kernighan" {
		t.Fatalf("Creators = %+v", item.Creators)
	}
	if item.Field("publisher") != "Addison-Wesley" || item.Field("ISBN") != "9780134190440" {
		t.Fatalf("book fields: pub=%q isbn=%q", item.Field("publisher"), item.Field("ISBN"))
	}
}

func TestCaptureLookupFailureGracefulFallback(t *testing.T) {
	html := `<html><head>
		<meta name="citation_title" content="Resilient Paper">
		<meta name="citation_doi" content="10.5555/offline.1">
	</head><body></body></html>`

	cap := New(LookupFunc(func(context.Context, string) ([]connector.ItemData, error) {
		return nil, errors.New("network unreachable")
	}))
	item, err := cap.Capture(context.Background(), "https://example.org/paper", html)
	if err != nil {
		t.Fatalf("expected graceful fallback, got err: %v", err)
	}
	if item.Title != "Resilient Paper" || item.Field("DOI") != "10.5555/offline.1" {
		t.Fatalf("unexpected fallback item: %+v", item)
	}
}

type mockNativeFetcher struct {
	body string
}

func (f mockNativeFetcher) Do(_ context.Context, req translate.HTTPRequest) (*translate.HTTPResponse, error) {
	if strings.Contains(req.URL, "api.crossref.org") {
		return &translate.HTTPResponse{
			Status: http.StatusOK,
			Text:   f.body,
		}, nil
	}
	return &translate.HTTPResponse{Status: http.StatusNotFound}, nil
}

func TestTranslateLookupIntegrationWithNativeService(t *testing.T) {
	crossrefJSON := `{
		"message": {
			"items": [{
				"type": "journal-article",
				"title": ["Native Searcher Enriched Title"],
				"container-title": ["Journal of Native Go"],
				"author": [{"given": "Grace", "family": "Hopper"}],
				"volume": "7",
				"issue": "2",
				"page": "10-20",
				"DOI": "10.1000/native.42",
				"issued": {"date-parts": [[2024, 3, 1]]}
			}]
		}
	}`
	svc := native.NewService(mockNativeFetcher{body: crossrefJSON})
	cap := New(TranslateLookup{Service: svc})
	cap.Now = fixedNow

	html := `<html><head><title>Page Wrapper</title></head><body><p>See doi: 10.1000/native.42 for details.</p></body></html>`
	item, err := cap.Capture(context.Background(), "https://example.org/p/42", html)
	if err != nil {
		t.Fatalf("Capture failed: %v", err)
	}
	if item.ItemType != "journalArticle" {
		t.Fatalf("ItemType = %q, want journalArticle", item.ItemType)
	}
	if item.Title != "Native Searcher Enriched Title" {
		t.Fatalf("Title = %q, want enriched title", item.Title)
	}
	if item.Field("publicationTitle") != "Journal of Native Go" {
		t.Fatalf("publicationTitle = %q", item.Field("publicationTitle"))
	}
	if len(item.Creators) != 1 || item.Creators[0].LastName != "Hopper" {
		t.Fatalf("Creators = %+v", item.Creators)
	}
}

func TestCaptureDublinCoreAndPubMedPMID(t *testing.T) {
	html := `<!DOCTYPE html>
<html>
<head>
  <title>PubMed Article</title>
  <meta name="DC.title" content="CRISPR Genome Editing Review">
  <meta name="DC.creator" content="Doudna, Jennifer A.">
  <meta name="DC.creator" content="Charpentier, Emmanuelle">
  <meta name="DC.date" content="2020-10-01">
  <meta name="DC.source" content="Science">
  <meta name="DC.identifier" content="pmid:33004512">
  <meta name="DC.identifier" content="doi:10.1126/science.abb1234">
  <meta name="DC.type" content="journalArticle">
</head>
<body></body>
</html>`

	item, ids, err := Extract("https://pubmed.ncbi.nlm.nih.gov/33004512/", html)
	if err != nil {
		t.Fatalf("Extract failed: %v", err)
	}
	if ids.PMID != "33004512" || ids.DOI != "10.1126/science.abb1234" {
		t.Fatalf("ids = %+v", ids)
	}
	if item.ItemType != "journalArticle" {
		t.Fatalf("ItemType = %q", item.ItemType)
	}
	if item.Title != "CRISPR Genome Editing Review" {
		t.Fatalf("Title = %q", item.Title)
	}
	if item.Field("PMID") != "33004512" || item.Field("DOI") != "10.1126/science.abb1234" {
		t.Fatalf("PMID=%q DOI=%q", item.Field("PMID"), item.Field("DOI"))
	}
	if len(item.Creators) != 2 || item.Creators[0].LastName != "Doudna" || item.Creators[1].LastName != "Charpentier" {
		t.Fatalf("Creators = %+v", item.Creators)
	}
}

func TestExtractHighwireBookSectionAndReport(t *testing.T) {
	bookHTML := `<!doctype html><html><head>
		<meta name="citation_title" content="Citation Graph Normalization">
		<meta name="citation_author" content="Smith, Alice">
		<meta name="citation_editor" content="Rossi, Elena">
		<meta name="citation_book_title" content="Handbook of Digital Libraries">
		<meta name="citation_publication_date" content="2024/03/10">
		<meta name="citation_firstpage" content="50">
		<meta name="citation_lastpage" content="75">
		<meta name="citation_publisher" content="MIT Press">
		<meta name="citation_isbn" content="978-0-262-00083-3">
	</head><body></body></html>`

	item, _, err := Extract("https://books.example.org/ch/1", bookHTML)
	if err != nil {
		t.Fatalf("Extract bookSection failed: %v", err)
	}
	if item.ItemType != "bookSection" {
		t.Fatalf("ItemType = %q, want bookSection", item.ItemType)
	}
	if item.Field("bookTitle") != "Handbook of Digital Libraries" {
		t.Fatalf("bookTitle = %q, want Handbook of Digital Libraries", item.Field("bookTitle"))
	}
	if len(item.Creators) != 2 || item.Creators[1].CreatorType != "editor" || item.Creators[1].LastName != "Rossi" {
		t.Fatalf("Creators = %+v, want author + editor", item.Creators)
	}

	reportHTML := `<!doctype html><html><head>
		<meta name="citation_title" content="Native Indexing Report">
		<meta name="citation_author" content="Chen, Wei">
		<meta name="citation_technical_report_institution" content="Systems Lab">
		<meta name="citation_technical_report_number" content="TR-2025-001">
		<meta name="citation_publication_date" content="2025">
	</head><body></body></html>`

	rep, _, err := Extract("https://lab.example.org/tr/1", reportHTML)
	if err != nil {
		t.Fatalf("Extract report failed: %v", err)
	}
	if rep.ItemType != "report" {
		t.Fatalf("ItemType = %q, want report", rep.ItemType)
	}
	if rep.Field("institution") != "Systems Lab" || rep.Field("reportNumber") != "TR-2025-001" {
		t.Fatalf("institution=%q reportNumber=%q", rep.Field("institution"), rep.Field("reportNumber"))
	}
}
