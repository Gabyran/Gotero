//go:build mygo_v0_pending

package app

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"image"
	"io"
	"net/http"
	"net/http/httptest"
	"runtime"
	"sort"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	"gotero/internal/bibtex"
	"gotero/internal/cite"
	"gotero/internal/citekey"
	"gotero/internal/connector"
	"gotero/internal/pdf/pdfengine"
	"gotero/internal/pdfapi"
	"gotero/internal/store"
	"gotero/internal/translate"
	"gotero/internal/translate/native"
	"gotero/internal/translate/native/formats/biblatex"
	nativebib "gotero/internal/translate/native/formats/bibtex"
	"gotero/internal/webcapture"
)

type syntheticPaper struct {
	Index      int
	CiteKey    string
	BibType    string // article, inproceedings, book, incollection, phdthesis, mastersthesis, techreport
	ItemType   string // Zotero itemType
	Title      string
	BibTitle   string // may have LaTeX escapes / {} protection
	Authors    []connector.Creator
	BibAuthors string
	Editors    []connector.Creator
	BibEditors string
	Container  string // journal / booktitle / proceedings
	Publisher  string
	Place      string
	University string
	Year       string
	Month      string
	Volume     string
	Issue      string
	Pages      string
	DOI        string
	ISSN       string
	ISBN       string
	URL        string
	Abstract   string
	Keywords   []string
	Language   string
	ArXiv      string
	PMID       string
	Note       string
	ReportNum  string
}

func validISBN13(prefix12 string) string {
	digits := strings.ReplaceAll(prefix12, "-", "")
	sum := 0
	for i := 0; i < 12; i++ {
		d := int(digits[i] - '0')
		if i%2 == 1 {
			sum += d * 3
		} else {
			sum += d
		}
	}
	check := (10 - (sum % 10)) % 10
	return fmt.Sprintf("%s-%d", prefix12, check)
}

func generate100Papers() []syntheticPaper {
	firstNames := []string{
		"Alice", "Bob", "Carlos", "Diana", "Elena", "François", "Grace", "Hiroshi",
		"Irene", "Jürgen", "Katarina", "Łukasz", "Maria", "Niels", "Ömer", "Priya",
		"Qing", "Rafael", "Sofia", "Takeshi",
	}
	lastNames := []string{
		"Smith", "Johnson", "García", "Müller", "Chen", "Patel", "O'Connor", "van der Berg",
		"de la Cruz", "Kowalski", "Nakamura", "Öztürk", "Lindqvist", "Fernández", "Kim", "Novák",
		"Rossi", "Dubois", "Al-Mansoor", "Svensson",
	}
	journals := []string{
		"Nature", "Science", "IEEE Transactions on Pattern Analysis and Machine Intelligence",
		"Journal of Machine Learning Research", "ACM Computing Surveys",
		"Proceedings of the National Academy of Sciences", "Communications of the ACM",
		"Physical Review Letters", "Cell", "The Lancet",
	}
	confs := []string{
		"Proceedings of the IEEE/CVF Conference on Computer Vision and Pattern Recognition (CVPR)",
		"Advances in Neural Information Processing Systems (NeurIPS)",
		"Proceedings of the International Conference on Machine Learning (ICML)",
		"Proceedings of the ACM SIGMOD International Conference on Management of Data",
		"Proceedings of the 62nd Annual Meeting of the Association for Computational Linguistics (ACL)",
	}
	publishers := []string{
		"Springer Nature", "MIT Press", "Cambridge University Press", "Oxford University Press", "ACM Press",
	}
	places := []string{"Berlin", "Cambridge, MA", "New York", "London", "Beijing"}
	months := []string{"jan", "feb", "mar", "apr", "may", "jun", "jul", "aug", "sep", "oct", "nov", "dec"}
	zhLast := []string{"张", "王", "李", "赵", "陈", "刘", "周", "吴", "徐", "孙"}
	zhFirst := []string{"伟", "芳", "明", "静", "强", "磊", "洋", "敏", "勇", "艳"}

	papers := make([]syntheticPaper, 0, 100)
	for i := 0; i < 100; i++ {
		idx := i + 1
		year := fmt.Sprintf("%d", 2015+(i%11))
		month := months[i%len(months)]
		p := syntheticPaper{
			Index:    idx,
			Year:     year,
			Month:    month,
			Language: "en",
			Keywords: []string{
				fmt.Sprintf("topic-%02d", (i%15)+1),
				fmt.Sprintf("benchmark-%d", (i%5)+1),
				"machine learning",
			},
			Abstract: fmt.Sprintf("This paper #%03d investigates scalable citation workflows, native PDF rendering, and indexing performance across large scholarly corpora with reproducible evaluation methodology.", idx),
		}

		// Author patterns: CJK (15%), corporate (5%), accented/multi-author (80%)
		switch {
		case i%7 == 0: // Chinese paper
			p.Language = "zh-CN"
			nAuth := 1 + (i % 3)
			var bibParts []string
			for a := 0; a < nAuth; a++ {
				ln := zhLast[(i+a)%len(zhLast)]
				fn := zhFirst[(i*2+a)%len(zhFirst)]
				p.Authors = append(p.Authors, connector.Creator{
					CreatorType: "author", FirstName: fn, LastName: ln,
				})
				bibParts = append(bibParts, fmt.Sprintf("%s, %s", ln, fn))
			}
			p.BibAuthors = strings.Join(bibParts, " and ")
		case i%20 == 19: // Institutional author
			org := fmt.Sprintf("Institute for Computational Research %d", idx)
			p.Authors = []connector.Creator{{CreatorType: "author", Name: org}}
			p.BibAuthors = "{" + org + "}"
		default:
			nAuth := 1 + (i % 4)
			var bibParts []string
			for a := 0; a < nAuth; a++ {
				fn := firstNames[(i+a*3)%len(firstNames)]
				ln := lastNames[(i*5+a*2)%len(lastNames)]
				p.Authors = append(p.Authors, connector.Creator{
					CreatorType: "author", FirstName: fn, LastName: ln,
				})
				bibParts = append(bibParts, fmt.Sprintf("%s, %s", ln, fn))
			}
			p.BibAuthors = strings.Join(bibParts, " and ")
		}

		p.CiteKey = fmt.Sprintf("paper%03d_%s", idx, year)

		switch {
		case i < 55: // journalArticle
			p.BibType = "article"
			p.ItemType = "journalArticle"
			if p.Language == "zh-CN" {
				p.Title = fmt.Sprintf("面向大规模文献管理的原生引擎性能优化研究（第%d篇）", idx)
				p.BibTitle = p.Title
				p.Container = "计算机学报"
			} else {
				p.Title = fmt.Sprintf("BERT and Transformer Scaling Laws in Domain %02d: Study %d", (i%10)+1, idx)
				p.BibTitle = fmt.Sprintf("{BERT} and Transformer Scaling Laws in Domain %02d: Study %d", (i%10)+1, idx)
				p.Container = journals[i%len(journals)]
			}
			p.Volume = fmt.Sprintf("%d", 10+(i%50))
			p.Issue = fmt.Sprintf("%d", 1+(i%12))
			startP := 100 + i*10
			p.Pages = fmt.Sprintf("%d–%d", startP, startP+14)
			p.DOI = fmt.Sprintf("10.1038/s41586-%s-%05d-x", year, idx)
			p.ISSN = fmt.Sprintf("1476-%04d", 4680+(i%10))
			p.URL = fmt.Sprintf("https://doi.org/%s", p.DOI)
			if i%5 == 0 {
				p.PMID = fmt.Sprintf("%d", 34000000+idx)
			}
			if i%6 == 0 {
				p.ArXiv = fmt.Sprintf("2401.%05d", idx)
			}
		case i < 75: // conferencePaper
			p.BibType = "inproceedings"
			p.ItemType = "conferencePaper"
			p.Title = fmt.Sprintf("Fast Concurrent PDF Rendering Pipeline for Research Tools %d", idx)
			p.BibTitle = fmt.Sprintf("Fast Concurrent {PDF} Rendering Pipeline for Research Tools %d", idx)
			p.Container = confs[i%len(confs)]
			p.Publisher = publishers[i%len(publishers)]
			p.Place = places[i%len(places)]
			startP := 10 + i*8
			p.Pages = fmt.Sprintf("%d–%d", startP, startP+11)
			p.DOI = fmt.Sprintf("10.1145/3600000.%06d", idx)
			p.URL = fmt.Sprintf("https://dl.acm.org/doi/%s", p.DOI)
		case i < 85: // book
			p.BibType = "book"
			p.ItemType = "book"
			p.Title = fmt.Sprintf("Foundations of Knowledge Systems Volume %d", idx)
			p.BibTitle = p.Title
			p.Publisher = publishers[i%len(publishers)]
			p.Place = places[i%len(places)]
			p.ISBN = validISBN13(fmt.Sprintf("978-0-262-%05d", idx))
			p.URL = fmt.Sprintf("https://books.example.org/item/%03d", idx)
		case i < 90: // bookSection
			p.BibType = "incollection"
			p.ItemType = "bookSection"
			p.Title = fmt.Sprintf("Citation Graph Normalization Techniques Part %d", idx)
			p.BibTitle = p.Title
			p.Container = fmt.Sprintf("Handbook of Digital Libraries Vol. %d", (i%3)+1)
			p.Publisher = publishers[i%len(publishers)]
			p.Place = places[i%len(places)]
			p.Pages = fmt.Sprintf("%d–%d", 50+i, 75+i)
			p.ISBN = validISBN13(fmt.Sprintf("978-3-030-%05d", idx))
			p.Editors = []connector.Creator{{CreatorType: "editor", FirstName: "Elena", LastName: "Rossi"}}
			p.BibEditors = "Rossi, Elena"
		case i < 95: // thesis
			if i%2 == 0 {
				p.BibType = "phdthesis"
			} else {
				p.BibType = "mastersthesis"
			}
			p.ItemType = "thesis"
			p.Title = fmt.Sprintf("High-Performance Indexing for Scholarly Archives %d", idx)
			p.BibTitle = p.Title
			p.University = fmt.Sprintf("University of Science and Technology %d", (i%5)+1)
			p.Place = places[i%len(places)]
		default: // report
			p.BibType = "techreport"
			p.ItemType = "report"
			p.Title = fmt.Sprintf("Technical Report on Native Reference Management %d", idx)
			p.BibTitle = p.Title
			p.Publisher = fmt.Sprintf("Research Lab %d", idx)
			p.Place = places[i%len(places)]
			p.ReportNum = fmt.Sprintf("TR-%s-%03d", year, idx)
			p.ArXiv = fmt.Sprintf("2502.%05d", idx)
			p.URL = fmt.Sprintf("https://arxiv.org/abs/%s", p.ArXiv)
		}

		if i%10 == 0 {
			p.Note = fmt.Sprintf("Benchmark note for paper %03d", idx)
		}

		papers = append(papers, p)
	}
	return papers
}

func buildBibTeXFile(papers []syntheticPaper) string {
	var b strings.Builder
	for _, p := range papers {
		fmt.Fprintf(&b, "@%s{%s,\n", p.BibType, p.CiteKey)
		fmt.Fprintf(&b, "  title = {%s},\n", p.BibTitle)
		fmt.Fprintf(&b, "  author = {%s},\n", p.BibAuthors)
		if p.BibEditors != "" {
			fmt.Fprintf(&b, "  editor = {%s},\n", p.BibEditors)
		}
		switch p.BibType {
		case "article":
			fmt.Fprintf(&b, "  journal = {%s},\n", p.Container)
		case "inproceedings", "incollection":
			fmt.Fprintf(&b, "  booktitle = {%s},\n", p.Container)
		}
		fmt.Fprintf(&b, "  year = {%s},\n", p.Year)
		if p.Month != "" {
			fmt.Fprintf(&b, "  month = %s,\n", p.Month)
		}
		if p.Volume != "" {
			fmt.Fprintf(&b, "  volume = {%s},\n", p.Volume)
		}
		if p.Issue != "" {
			fmt.Fprintf(&b, "  number = {%s},\n", p.Issue)
		}
		if p.ReportNum != "" {
			fmt.Fprintf(&b, "  number = {%s},\n", p.ReportNum)
		}
		if p.Pages != "" {
			fmt.Fprintf(&b, "  pages = {%s},\n", strings.ReplaceAll(p.Pages, "–", "--"))
		}
		if p.DOI != "" {
			fmt.Fprintf(&b, "  doi = {%s},\n", p.DOI)
		}
		if p.ISSN != "" {
			fmt.Fprintf(&b, "  issn = {%s},\n", p.ISSN)
		}
		if p.ISBN != "" {
			fmt.Fprintf(&b, "  isbn = {%s},\n", p.ISBN)
		}
		if p.Publisher != "" && p.BibType != "techreport" {
			fmt.Fprintf(&b, "  publisher = {%s},\n", p.Publisher)
		}
		if p.BibType == "techreport" && p.Publisher != "" {
			fmt.Fprintf(&b, "  institution = {%s},\n", p.Publisher)
		}
		if p.University != "" {
			fmt.Fprintf(&b, "  school = {%s},\n", p.University)
		}
		if p.Place != "" {
			fmt.Fprintf(&b, "  address = {%s},\n", p.Place)
		}
		if p.URL != "" {
			fmt.Fprintf(&b, "  url = {%s},\n", p.URL)
		}
		if p.Abstract != "" {
			fmt.Fprintf(&b, "  abstract = {%s},\n", p.Abstract)
		}
		if len(p.Keywords) > 0 {
			fmt.Fprintf(&b, "  keywords = {%s},\n", strings.Join(p.Keywords, ", "))
		}
		if p.Language != "" {
			fmt.Fprintf(&b, "  language = {%s},\n", p.Language)
		}
		if p.ArXiv != "" {
			fmt.Fprintf(&b, "  eprint = {%s},\n  eprinttype = {arXiv},\n", p.ArXiv)
		}
		if p.PMID != "" {
			fmt.Fprintf(&b, "  pmid = {%s},\n", p.PMID)
		}
		if p.Note != "" {
			fmt.Fprintf(&b, "  note = {%s},\n", p.Note)
		}
		b.WriteString("}\n\n")
	}
	return b.String()
}

func escapeHTMLAttr(s string) string {
	r := strings.NewReplacer("&", "&amp;", "\"", "&quot;", "<", "&lt;", ">", "&gt;")
	return r.Replace(s)
}

func buildPaperHTML(p syntheticPaper) (string, string) {
	pageURL := p.URL
	if pageURL == "" {
		pageURL = fmt.Sprintf("https://papers.example.org/article/%03d", p.Index)
	}
	var b strings.Builder
	b.WriteString("<!DOCTYPE html><html lang=\"" + escapeHTMLAttr(p.Language) + "\"><head><meta charset=\"utf-8\">")
	fmt.Fprintf(&b, "<title>%s</title>", escapeHTMLAttr(p.Title))
	fmt.Fprintf(&b, "<meta name=\"citation_title\" content=\"%s\">", escapeHTMLAttr(p.Title))
	for _, a := range p.Authors {
		name := a.Name
		if name == "" {
			name = a.LastName + ", " + a.FirstName
		}
		fmt.Fprintf(&b, "<meta name=\"citation_author\" content=\"%s\">", escapeHTMLAttr(name))
	}
	fmt.Fprintf(&b, "<meta name=\"citation_publication_date\" content=\"%s/05/15\">", escapeHTMLAttr(p.Year))
	switch p.ItemType {
	case "journalArticle":
		fmt.Fprintf(&b, "<meta name=\"citation_journal_title\" content=\"%s\">", escapeHTMLAttr(p.Container))
	case "conferencePaper":
		fmt.Fprintf(&b, "<meta name=\"citation_conference_title\" content=\"%s\">", escapeHTMLAttr(p.Container))
	case "bookSection":
		fmt.Fprintf(&b, "<meta name=\"citation_book_title\" content=\"%s\">", escapeHTMLAttr(p.Container))
	case "thesis":
		fmt.Fprintf(&b, "<meta name=\"citation_dissertation_institution\" content=\"%s\">", escapeHTMLAttr(p.University))
	case "report":
		fmt.Fprintf(&b, "<meta name=\"citation_technical_report_institution\" content=\"%s\">", escapeHTMLAttr(p.Publisher))
	}
	if p.Volume != "" {
		fmt.Fprintf(&b, "<meta name=\"citation_volume\" content=\"%s\">", escapeHTMLAttr(p.Volume))
	}
	if p.Issue != "" {
		fmt.Fprintf(&b, "<meta name=\"citation_issue\" content=\"%s\">", escapeHTMLAttr(p.Issue))
	}
	if p.Pages != "" {
		parts := strings.Split(strings.ReplaceAll(p.Pages, "–", "-"), "-")
		if len(parts) == 2 {
			fmt.Fprintf(&b, "<meta name=\"citation_firstpage\" content=\"%s\">", escapeHTMLAttr(parts[0]))
			fmt.Fprintf(&b, "<meta name=\"citation_lastpage\" content=\"%s\">", escapeHTMLAttr(parts[1]))
		}
	}
	if p.DOI != "" {
		fmt.Fprintf(&b, "<meta name=\"citation_doi\" content=\"%s\">", escapeHTMLAttr(p.DOI))
	}
	if p.ISSN != "" {
		fmt.Fprintf(&b, "<meta name=\"citation_issn\" content=\"%s\">", escapeHTMLAttr(p.ISSN))
	}
	if p.ISBN != "" {
		fmt.Fprintf(&b, "<meta name=\"citation_isbn\" content=\"%s\">", escapeHTMLAttr(p.ISBN))
	}
	if p.Publisher != "" {
		fmt.Fprintf(&b, "<meta name=\"citation_publisher\" content=\"%s\">", escapeHTMLAttr(p.Publisher))
	}
	if p.PMID != "" {
		fmt.Fprintf(&b, "<meta name=\"citation_pmid\" content=\"%s\">", escapeHTMLAttr(p.PMID))
	}
	if p.ArXiv != "" && p.ItemType == "report" {
		fmt.Fprintf(&b, "<meta name=\"citation_arxiv_id\" content=\"%s\">", escapeHTMLAttr(p.ArXiv))
	}
	if p.Abstract != "" {
		fmt.Fprintf(&b, "<meta name=\"citation_abstract\" content=\"%s\">", escapeHTMLAttr(p.Abstract))
	}
	if len(p.Keywords) > 0 {
		fmt.Fprintf(&b, "<meta name=\"citation_keywords\" content=\"%s\">", escapeHTMLAttr(strings.Join(p.Keywords, "; ")))
	}
	if p.Language != "" {
		fmt.Fprintf(&b, "<meta name=\"citation_language\" content=\"%s\">", escapeHTMLAttr(p.Language))
	}
	b.WriteString("</head><body><h1>" + escapeHTMLAttr(p.Title) + "</h1><p>" + escapeHTMLAttr(p.Abstract) + "</p></body></html>")
	return pageURL, b.String()
}

func pdfEscapeString(s string) string {
	var b strings.Builder
	for _, r := range s {
		if r < 32 || r > 126 {
			b.WriteByte(' ')
			continue
		}
		switch r {
		case '(', ')', '\\':
			b.WriteByte('\\')
		}
		b.WriteRune(r)
	}
	return b.String()
}

// buildSyntheticPDF generates a valid multi-page PDF 1.4 document with real
// text streams and Helvetica font so pdfengine parses, extracts text, and renders it.
func buildSyntheticPDF(title, author string, numPages int) []byte {
	var buf bytes.Buffer
	buf.WriteString("%PDF-1.4\n")
	// Objects:
	// 1: Catalog
	// 2: Pages
	// 3: Font (Helvetica)
	// For page i (0..numPages-1):
	//   pageObj = 4 + i*2
	//   contentObj = 5 + i*2
	totalObjs := 3 + numPages*2
	offsets := make([]int, totalObjs+1)

	writeObj := func(id int, body string) {
		offsets[id] = buf.Len()
		fmt.Fprintf(&buf, "%d 0 obj\n%s\nendobj\n", id, body)
	}

	writeObj(1, "<< /Type /Catalog /Pages 2 0 R >>")
	var kids []string
	for i := 0; i < numPages; i++ {
		kids = append(kids, fmt.Sprintf("%d 0 R", 4+i*2))
	}
	writeObj(2, fmt.Sprintf("<< /Type /Pages /Kids [%s] /Count %d >>", strings.Join(kids, " "), numPages))
	writeObj(3, "<< /Type /Font /Subtype /Type1 /BaseFont /Helvetica >>")

	safeTitle := pdfEscapeString(title)
	if len(safeTitle) > 80 {
		safeTitle = safeTitle[:80]
	}
	safeAuthor := pdfEscapeString(author)
	for i := 0; i < numPages; i++ {
		pageID := 4 + i*2
		contentID := 5 + i*2
		writeObj(pageID, fmt.Sprintf("<< /Type /Page /Parent 2 0 R /MediaBox [0 0 612 792] /Resources << /Font << /F1 3 0 R >> >> /Contents %d 0 R >>", contentID))

		var stream bytes.Buffer
		fmt.Fprintf(&stream, "BT\n/F1 16 Tf\n54 720 Td\n(%s) Tj\n", safeTitle)
		fmt.Fprintf(&stream, "/F1 11 Tf\n0 -24 Td\n(Authors: %s  |  Page %d of %d) Tj\n", safeAuthor, i+1, numPages)
		for line := 0; line < 18; line++ {
			fmt.Fprintf(&stream, "0 -22 Td\n(Section %d.%d: Performance analysis of native PDF rendering, citation verification, and concurrent tabs.) Tj\n", i+1, line+1)
		}
		stream.WriteString("ET\n")
		writeObj(contentID, fmt.Sprintf("<< /Length %d >>\nstream\n%sendstream", stream.Len(), stream.String()))
	}

	xrefPos := buf.Len()
	fmt.Fprintf(&buf, "xref\n0 %d\n0000000000 65535 f \n", totalObjs+1)
	for id := 1; id <= totalObjs; id++ {
		fmt.Fprintf(&buf, "%010d 00000 n \n", offsets[id])
	}
	fmt.Fprintf(&buf, "trailer\n<< /Size %d /Root 1 0 R >>\nstartxref\n%d\n%%%%EOF\n", totalObjs+1, xrefPos)
	return buf.Bytes()
}

func Test100Papers_BibTeXImport_Citations_And_Export(t *testing.T) {
	papers := generate100Papers()
	bibContent := buildBibTeXFile(papers)
	t.Logf("Generated 100-paper BibTeX corpus: %d bytes", len(bibContent))

	// 1. Parse BibTeX via native translator service
	svc := native.NewService(nil)
	ctx := context.Background()
	t0 := time.Now()
	res, err := svc.ImportString(ctx, bibContent, translate.ImportOptions{Filename: "papers_100.bib"})
	if err != nil {
		t.Fatalf("BibTeX ImportString failed: %v", err)
	}
	parseDur := time.Since(t0)
	t.Logf("[PERF] BibTeX parse (100 papers): %s, items=%d", parseDur.Round(100*time.Microsecond), len(res.Items))

	// 2. Save into fresh App & Store (mimicking real importOneFile -> saveTranslatedImport)
	a, _ := freshApp(t)
	if err := a.installBundledStyles(); err != nil {
		t.Fatal(err)
	}
	t1 := time.Now()
	nSaved, _, err := a.saveTranslatedImport(ctx, 1, 0, *res, "100 Papers Import", "", false)
	if err != nil {
		t.Fatalf("saveTranslatedImport failed: %v", err)
	}
	saveDur := time.Since(t1)
	t.Logf("[PERF] Save 100 papers + collection + search index: %s (saved=%d, %.2fms/item)",
		saveDur.Round(time.Millisecond), nSaved, float64(saveDur.Milliseconds())/float64(max(1, nSaved)))

	// 3. Assign citation keys
	t2 := time.Now()
	assigned, err := citekey.Assign(ctx, a.st)
	if err != nil {
		t.Fatalf("citekey.Assign failed: %v", err)
	}
	ckDur := time.Since(t2)
	t.Logf("[PERF] citekey.Assign (100 papers): %s (assigned=%d)", ckDur.Round(100*time.Microsecond), assigned)

	// 4. Verify citation data integrity for all 100 imported papers
	allItems, err := a.st.Items(ctx, 1)
	if err != nil {
		t.Fatalf("st.Items failed: %v", err)
	}
	byTitle := map[string]connector.Item{}
	regularItems := make([]connector.Item, 0, 100)
	noteCount := 0
	for _, it := range allItems {
		if it.Data.ItemType == "note" {
			noteCount++
			continue
		}
		if it.Data.ItemType == "attachment" {
			continue
		}
		regularItems = append(regularItems, it)
		byTitle[it.Data.Title] = it
	}
	t.Logf("Stored regular items=%d, notes=%d", len(regularItems), noteCount)
	if len(regularItems) != 100 {
		t.Errorf("expected 100 regular items, got %d", len(regularItems))
	}

	citeKeys := map[string]bool{}
	var dataIssues []string
	for _, want := range papers {
		got, ok := byTitle[want.Title]
		if !ok {
			dataIssues = append(dataIssues, fmt.Sprintf("paper#%03d missing title %q", want.Index, want.Title))
			continue
		}
		d := got.Data
		if d.ItemType != want.ItemType {
			dataIssues = append(dataIssues, fmt.Sprintf("paper#%03d itemType=%q want %q", want.Index, d.ItemType, want.ItemType))
		}
		if len(d.Creators) != len(want.Authors)+len(want.Editors) {
			dataIssues = append(dataIssues, fmt.Sprintf("paper#%03d creators=%d want %d", want.Index, len(d.Creators), len(want.Authors)+len(want.Editors)))
		}
		if !strings.HasPrefix(d.Field("date"), want.Year) {
			dataIssues = append(dataIssues, fmt.Sprintf("paper#%03d date=%q want year %s", want.Index, d.Field("date"), want.Year))
		}
		if want.DOI != "" && d.Field("DOI") != want.DOI {
			dataIssues = append(dataIssues, fmt.Sprintf("paper#%03d DOI=%q want %q", want.Index, d.Field("DOI"), want.DOI))
		}
		if want.ISBN != "" && d.Field("ISBN") != want.ISBN {
			dataIssues = append(dataIssues, fmt.Sprintf("paper#%03d ISBN=%q want %q", want.Index, d.Field("ISBN"), want.ISBN))
		}
		if want.ISSN != "" && d.Field("ISSN") != want.ISSN {
			dataIssues = append(dataIssues, fmt.Sprintf("paper#%03d ISSN=%q want %q", want.Index, d.Field("ISSN"), want.ISSN))
		}
		if want.Volume != "" && d.Field("volume") != want.Volume {
			dataIssues = append(dataIssues, fmt.Sprintf("paper#%03d volume=%q want %q", want.Index, d.Field("volume"), want.Volume))
		}
		if want.Issue != "" && d.Field("issue") != want.Issue {
			dataIssues = append(dataIssues, fmt.Sprintf("paper#%03d issue=%q want %q", want.Index, d.Field("issue"), want.Issue))
		}
		if want.Pages != "" && d.Field("pages") != want.Pages {
			dataIssues = append(dataIssues, fmt.Sprintf("paper#%03d pages=%q want %q", want.Index, d.Field("pages"), want.Pages))
		}
		if want.Container != "" {
			var gotContainer string
			switch want.ItemType {
			case "journalArticle":
				gotContainer = d.Field("publicationTitle")
			case "conferencePaper":
				gotContainer = d.Field("proceedingsTitle")
			case "bookSection":
				gotContainer = d.Field("bookTitle")
			}
			if gotContainer != want.Container {
				dataIssues = append(dataIssues, fmt.Sprintf("paper#%03d (%s) container=%q want %q (pub=%q proc=%q book=%q)",
					want.Index, want.ItemType, gotContainer, want.Container,
					d.Field("publicationTitle"), d.Field("proceedingsTitle"), d.Field("bookTitle")))
			}
		}
		if want.University != "" && d.Field("university") != want.University {
			dataIssues = append(dataIssues, fmt.Sprintf("paper#%03d university=%q want %q (publisher=%q)",
				want.Index, d.Field("university"), want.University, d.Field("publisher")))
		}
		if want.ItemType == "report" && want.Publisher != "" && d.Field("institution") != want.Publisher {
			dataIssues = append(dataIssues, fmt.Sprintf("paper#%03d institution=%q want %q (publisher=%q)",
				want.Index, d.Field("institution"), want.Publisher, d.Field("publisher")))
		}
		if len(d.Tags) != len(want.Keywords) {
			dataIssues = append(dataIssues, fmt.Sprintf("paper#%03d tags=%d want %d", want.Index, len(d.Tags), len(want.Keywords)))
		}
		ck := d.Field("citationKey")
		if ck == "" {
			dataIssues = append(dataIssues, fmt.Sprintf("paper#%03d missing citationKey", want.Index))
		} else if citeKeys[strings.ToLower(ck)] {
			dataIssues = append(dataIssues, fmt.Sprintf("paper#%03d duplicate citationKey %q", want.Index, ck))
		} else {
			citeKeys[strings.ToLower(ck)] = true
		}
	}
	if len(dataIssues) > 0 {
		limit := min(20, len(dataIssues))
		t.Errorf("Found %d BibTeX citation data issues (showing first %d):\n%s",
			len(dataIssues), limit, strings.Join(dataIssues[:limit], "\n"))
	}

	// 5. CSL Conversion & Bibliography Formatting (APA + GB/T 7714) for all 100 papers
	t3 := time.Now()
	conv, err := cite.NewConverter("en-US")
	if err != nil {
		t.Fatal(err)
	}
	cslItems := make([]map[string]any, 0, len(regularItems))
	itemIDs := make([]int64, 0, len(regularItems))
	for _, it := range regularItems {
		raw, _ := json.Marshal(it.Data)
		var m map[string]any
		_ = json.Unmarshal(raw, &m)
		cslItem, err := conv.ItemToCSL(m)
		if err != nil {
			t.Errorf("ItemToCSL(%s) failed: %v", it.Key, err)
			continue
		}
		if cslItem["title"] == "" || cslItem["title"] == nil {
			t.Errorf("CSL item %s missing title", it.Key)
		}
		if cslItem["issued"] == nil {
			t.Errorf("CSL item %s missing issued date", it.Key)
		}
		if cslItem["author"] == nil && cslItem["editor"] == nil {
			t.Errorf("CSL item %s missing author/editor", it.Key)
		}
		cslItems = append(cslItems, cslItem)
		id, _ := a.st.ItemIDByKey(1, it.Key)
		if id != 0 {
			itemIDs = append(itemIDs, id)
		}
	}
	cslConvDur := time.Since(t3)
	t.Logf("[PERF] ItemToCSL (100 papers): %s", cslConvDur.Round(100*time.Microsecond))

	apa := bundledStyleID(t, a, "/apa")
	if err := a.setQuickCopyFormat(quickCopyFormat{style: apa, locale: "en-US"}); err != nil {
		t.Fatal(err)
	}
	t4 := time.Now()
	bibOut, err := a.copyContent(ctx, itemIDs, false)
	if err != nil {
		t.Fatalf("APA bibliography for 100 papers failed: %v", err)
	}
	apaDur := time.Since(t4)
	t.Logf("[PERF] APA bibliography formatting (100 papers): %s, textLen=%d", apaDur.Round(time.Millisecond), len(bibOut.Text))
	if strings.Contains(bibOut.Text, "<div") {
		t.Errorf("APA bibliography text contains raw HTML markup")
	}
	missingInBib := 0
	for _, p := range papers {
		// Check title prefix or year appears in rendered bibliography
		if !strings.Contains(bibOut.Text, p.Year) {
			missingInBib++
		}
	}
	if missingInBib > 0 {
		t.Errorf("%d papers' years missing in APA bibliography", missingInBib)
	}

	// Also verify GB/T 7714-2015 (zh-CN) bibliography formatting across all 100 papers
	gbt := bundledStyleID(t, a, "/china-national-standard-gb-t-7714-2015-numeric")
	if err := a.setQuickCopyFormat(quickCopyFormat{style: gbt, locale: "zh-CN"}); err != nil {
		t.Fatal(err)
	}
	t4b := time.Now()
	gbtOut, err := a.copyContent(ctx, itemIDs, false)
	if err != nil {
		t.Fatalf("GB/T 7714 bibliography for 100 papers failed: %v", err)
	}
	t.Logf("[PERF] GB/T 7714 bibliography formatting (100 papers): %s, textLen=%d",
		time.Since(t4b).Round(time.Millisecond), len(gbtOut.Text))
	if !strings.Contains(gbtOut.Text, "[100]") {
		t.Errorf("GB/T 7714 bibliography missing entry [100]")
	}
	if !strings.Contains(gbtOut.Text, "计算机学报") {
		t.Errorf("GB/T 7714 bibliography missing Chinese journal title")
	}
	if !strings.Contains(strings.ToUpper(gbtOut.Text), "INSTITUTE FOR COMPUTATIONAL RESEARCH") {
		t.Errorf("GB/T 7714 bibliography missing institutional author")
	}
	if !strings.Contains(bibOut.Text, "Institute for Computational Research") {
		t.Errorf("APA bibliography missing institutional author")
	}

	// 6. Export to BibTeX & BibLaTeX and verify round-trip
	t5 := time.Now()
	bibOutBytes := bibtex.Render(regularItems, bibtex.Options{})
	bibLaTeXBytes := bibtex.Render(regularItems, bibtex.Options{BibLaTeX: true})
	trItems := make([]translate.Item, 0, len(regularItems))
	for _, it := range regularItems {
		raw, _ := json.Marshal(it.Data)
		var m translate.Item
		_ = json.Unmarshal(raw, &m)
		trItems = append(trItems, m)
	}
	nativeBibOut, err := nativebib.ExportFormat(native.ExportInput{Items: trItems})
	if err != nil {
		t.Fatalf("native BibTeX export failed: %v", err)
	}
	nativeBibLaTeXOut, err := biblatex.Export(ctx, native.ExportInput{Items: trItems})
	if err != nil {
		t.Fatalf("native BibLaTeX export failed: %v", err)
	}
	expDur := time.Since(t5)
	t.Logf("[PERF] Export 100 papers (bibtex.Render + BibLaTeX + native BibTeX + native BibLaTeX): %s (sizes: %d, %d, %d, %d)",
		expDur.Round(100*time.Microsecond), len(bibOutBytes), len(bibLaTeXBytes), len(nativeBibOut), len(nativeBibLaTeXOut))

	// Re-import exported BibTeX and verify 100 entries survive round-trip
	rtRes, err := svc.ImportString(ctx, string(bibOutBytes), translate.ImportOptions{Filename: "roundtrip.bib"})
	if err != nil {
		t.Fatalf("round-trip BibTeX re-import failed: %v", err)
	}
	if len(rtRes.Items) != 100 {
		t.Errorf("round-trip BibTeX items=%d want 100", len(rtRes.Items))
	}
}

func Test100Papers_BrowserExtensionSave_ConnectorAndCapture(t *testing.T) {
	papers := generate100Papers()
	pdfTemplate := buildSyntheticPDF("Browser Captured Paper", "Author", 3)

	t.Run("ZoteroConnector_100Papers", func(t *testing.T) {
		a, _ := freshApp(t)
		selection := connector.NewStaticSelection(a.st)
		selection.Set("L1")
		srv, err := connector.New(connector.Config{
			Port:      0,
			Version:   "10.0.7",
			Store:     a.st,
			Prefs:     a.st,
			Selection: selection,
			Importer:  a,
		})
		if err != nil {
			t.Fatal(err)
		}
		ts := httptest.NewServer(srv)
		defer ts.Close()

		// Save 100 papers via /connector/saveItems + /connector/saveAttachment (concurrently across 4 workers like multi-tab saves)
		t0 := time.Now()
		var wg sync.WaitGroup
		errCh := make(chan error, 100)
		sem := make(chan struct{}, 4)
		for _, p := range papers {
			p := p
			wg.Add(1)
			sem <- struct{}{}
			go func() {
				defer wg.Done()
				defer func() { <-sem }()
				sessID := fmt.Sprintf("sess-%03d", p.Index)
				item := map[string]any{
					"id":               fmt.Sprintf("item-%03d", p.Index),
					"itemType":         p.ItemType,
					"title":            p.Title,
					"creators":         p.Authors,
					"date":             p.Year,
					"DOI":              p.DOI,
					"ISSN":             p.ISSN,
					"ISBN":             p.ISBN,
					"volume":           p.Volume,
					"issue":            p.Issue,
					"pages":            p.Pages,
					"url":              p.URL,
					"abstractNote":     p.Abstract,
					"language":         p.Language,
					"publicationTitle": p.Container,
				}
				if p.ItemType == "conferencePaper" {
					delete(item, "publicationTitle")
					item["proceedingsTitle"] = p.Container
				} else if p.ItemType == "bookSection" {
					delete(item, "publicationTitle")
					item["bookTitle"] = p.Container
				}
				if p.Publisher != "" {
					item["publisher"] = p.Publisher
				}
				if p.University != "" {
					item["university"] = p.University
				}
				payload, _ := json.Marshal(map[string]any{
					"sessionID": sessID,
					"uri":       p.URL,
					"items":     []any{item},
				})
				req, _ := http.NewRequest(http.MethodPost, ts.URL+"/connector/saveItems", bytes.NewReader(payload))
				req.Header.Set("Content-Type", "application/json")
				req.Header.Set("X-Zotero-Connector-API-Version", "3")
				resp, err := http.DefaultClient.Do(req)
				if err != nil {
					errCh <- fmt.Errorf("paper %d saveItems: %w", p.Index, err)
					return
				}
				body, _ := io.ReadAll(resp.Body)
				resp.Body.Close()
				if resp.StatusCode != 201 {
					errCh <- fmt.Errorf("paper %d saveItems status=%d body=%s", p.Index, resp.StatusCode, string(body))
					return
				}

				// Upload PDF attachment
				meta, _ := json.Marshal(map[string]any{
					"id":           fmt.Sprintf("att-%03d", p.Index),
					"parentItemID": fmt.Sprintf("item-%03d", p.Index),
					"sessionID":    sessID,
					"title":        fmt.Sprintf("paper_%03d.pdf", p.Index),
					"url":          fmt.Sprintf("https://papers.example.org/pdf/%03d.pdf", p.Index),
					"contentType":  "application/pdf",
				})
				attReq, _ := http.NewRequest(http.MethodPost, ts.URL+"/connector/saveAttachment", bytes.NewReader(pdfTemplate))
				attReq.Header.Set("Content-Type", "application/pdf")
				attReq.Header.Set("X-Metadata", string(meta))
				attReq.Header.Set("X-Zotero-Connector-API-Version", "3")
				attResp, err := http.DefaultClient.Do(attReq)
				if err != nil {
					errCh <- fmt.Errorf("paper %d saveAttachment: %w", p.Index, err)
					return
				}
				attBody, _ := io.ReadAll(attResp.Body)
				attResp.Body.Close()
				if attResp.StatusCode != 201 {
					errCh <- fmt.Errorf("paper %d saveAttachment status=%d body=%s", p.Index, attResp.StatusCode, string(attBody))
					return
				}
			}()
		}
		wg.Wait()
		close(errCh)
		for err := range errCh {
			t.Error(err)
		}
		dur := time.Since(t0)
		t.Logf("[PERF] Zotero Connector save 100 papers + 100 PDFs (4 concurrent): %s (%.2fms/paper)",
			dur.Round(time.Millisecond), float64(dur.Milliseconds())/100.0)

		items, err := a.st.Items(context.Background(), 1)
		if err != nil {
			t.Fatal(err)
		}
		reg, att := 0, 0
		for _, it := range items {
			if it.Data.ItemType == "attachment" {
				att++
			} else {
				reg++
			}
		}
		if reg != 100 || att != 100 {
			t.Errorf("Connector stored reg=%d att=%d, want 100/100", reg, att)
		}
	})

	t.Run("GoteroCaptureServer_100Papers", func(t *testing.T) {
		a, _ := freshApp(t)
		selection := connector.NewStaticSelection(a.st)
		selection.Set("L1")
		srv, err := connector.NewCaptureServer(connector.CaptureConfig{
			Host:      "127.0.0.1",
			Ephemeral: true,
			Version:   "10.0.7",
			Store:     a.st,
			Prefs:     a.st,
			Selection: selection,
			Importer:  a,
			Capturer:  webcapture.New(nil), // offline HTML metadata capture
		})
		if err != nil {
			t.Fatal(err)
		}
		ts := httptest.NewServer(srv)
		defer ts.Close()

		// Pair extension client
		pairResp, err := http.Post(ts.URL+"/gotero/v1/pair/start", "application/json", strings.NewReader(`{"clientName":"Chrome Test","browser":"chrome"}`))
		if err != nil {
			t.Fatal(err)
		}
		var pairStart struct {
			PairID string `json:"pairID"`
		}
		_ = json.NewDecoder(pairResp.Body).Decode(&pairStart)
		pairResp.Body.Close()
		if _, err := srv.ApprovePairing(pairStart.PairID); err != nil {
			t.Fatalf("pairing approve failed: %v", err)
		}
		statusResp, err := http.Get(ts.URL + "/gotero/v1/pair/status?id=" + pairStart.PairID)
		if err != nil {
			t.Fatal(err)
		}
		var pairStatus connector.PairingStatusResult
		_ = json.NewDecoder(statusResp.Body).Decode(&pairStatus)
		statusResp.Body.Close()
		token := pairStatus.Token
		if token == "" {
			t.Fatalf("empty pairing token: %+v", pairStatus)
		}

		pdfB64 := base64.StdEncoding.EncodeToString(pdfTemplate)
		t0 := time.Now()
		var wg sync.WaitGroup
		errCh := make(chan error, 100)
		sem := make(chan struct{}, 4)
		for _, p := range papers {
			p := p
			wg.Add(1)
			sem <- struct{}{}
			go func() {
				defer wg.Done()
				defer func() { <-sem }()
				pageURL, htmlDoc := buildPaperHTML(p)
				payload, _ := json.Marshal(map[string]any{
					"url":   pageURL,
					"html":  htmlDoc,
					"title": p.Title,
					"tags":  []string{"browser-capture"},
					"attachments": []map[string]any{{
						"title":       fmt.Sprintf("paper_%03d.pdf", p.Index),
						"filename":    fmt.Sprintf("paper_%03d.pdf", p.Index),
						"contentType": "application/pdf",
						"dataBase64":  pdfB64,
					}},
				})
				req, _ := http.NewRequest(http.MethodPost, ts.URL+"/gotero/v1/capture", bytes.NewReader(payload))
				req.Header.Set("Content-Type", "application/json")
				req.Header.Set("Authorization", "Bearer "+token)
				resp, err := http.DefaultClient.Do(req)
				if err != nil {
					errCh <- fmt.Errorf("capture paper %d: %w", p.Index, err)
					return
				}
				body, _ := io.ReadAll(resp.Body)
				resp.Body.Close()
				if resp.StatusCode != 201 {
					errCh <- fmt.Errorf("capture paper %d status=%d body=%s", p.Index, resp.StatusCode, string(body))
					return
				}
			}()
		}
		wg.Wait()
		close(errCh)
		for err := range errCh {
			t.Error(err)
		}
		dur := time.Since(t0)
		t.Logf("[PERF] Gotero Capture /capture/page 100 papers + 100 PDFs (4 concurrent): %s (%.2fms/paper)",
			dur.Round(time.Millisecond), float64(dur.Milliseconds())/100.0)

		items, err := a.st.Items(context.Background(), 1)
		if err != nil {
			t.Fatal(err)
		}
		byTitle := map[string]connector.Item{}
		attCount := 0
		for _, it := range items {
			if it.Data.ItemType == "attachment" {
				attCount++
				continue
			}
			byTitle[it.Data.Title] = it
		}
		if len(byTitle) != 100 || attCount != 100 {
			t.Errorf("Capture stored regular=%d att=%d, want 100/100", len(byTitle), attCount)
		}

		// Audit citation data fidelity of browser-captured papers
		var issues []string
		for _, want := range papers {
			got, ok := byTitle[want.Title]
			if !ok {
				issues = append(issues, fmt.Sprintf("capture#%03d missing %q", want.Index, want.Title))
				continue
			}
			d := got.Data
			if want.DOI != "" && d.Field("DOI") != want.DOI {
				issues = append(issues, fmt.Sprintf("capture#%03d DOI=%q want %q", want.Index, d.Field("DOI"), want.DOI))
			}
			if want.ISBN != "" && strings.ReplaceAll(d.Field("ISBN"), "-", "") != strings.ReplaceAll(want.ISBN, "-", "") {
				issues = append(issues, fmt.Sprintf("capture#%03d ISBN=%q want %q", want.Index, d.Field("ISBN"), want.ISBN))
			}
			if !strings.HasPrefix(d.Field("date"), want.Year) {
				issues = append(issues, fmt.Sprintf("capture#%03d date=%q want %s", want.Index, d.Field("date"), want.Year))
			}
			if len(d.Creators) != len(want.Authors) {
				issues = append(issues, fmt.Sprintf("capture#%03d creators=%d want %d", want.Index, len(d.Creators), len(want.Authors)))
			}
			if want.ItemType == "bookSection" && d.Field("bookTitle") != want.Container {
				issues = append(issues, fmt.Sprintf("capture#%03d bookSection bookTitle=%q want %q (pubTitle=%q, itemType=%q)",
					want.Index, d.Field("bookTitle"), want.Container, d.Field("publicationTitle"), d.ItemType))
			}
			if want.ItemType == "conferencePaper" && d.Field("proceedingsTitle") != want.Container {
				issues = append(issues, fmt.Sprintf("capture#%03d conferencePaper proceedingsTitle=%q want %q (itemType=%q)",
					want.Index, d.Field("proceedingsTitle"), want.Container, d.ItemType))
			}
		}
		if len(issues) > 0 {
			limit := min(20, len(issues))
			t.Errorf("Found %d Browser Capture citation data issues (showing first %d):\n%s",
				len(issues), limit, strings.Join(issues[:limit], "\n"))
		}
	})

	t.Run("GoteroCaptureImportAndSave_100Papers", func(t *testing.T) {
		a, _ := freshApp(t)
		selection := connector.NewStaticSelection(a.st)
		selection.Set("L1")
		srv, err := connector.NewCaptureServer(connector.CaptureConfig{
			Host:      "127.0.0.1",
			Ephemeral: true,
			Version:   "10.0.7",
			Store:     a.st,
			Prefs:     a.st,
			Selection: selection,
			Importer:  a,
			Capturer:  webcapture.New(nil),
		})
		if err != nil {
			t.Fatal(err)
		}
		ts := httptest.NewServer(srv)
		defer ts.Close()

		pairResp, err := http.Post(ts.URL+"/gotero/v1/pair/start", "application/json", strings.NewReader(`{"clientName":"Import Test","browser":"firefox"}`))
		if err != nil {
			t.Fatal(err)
		}
		var pairStart struct {
			PairID string `json:"pairID"`
		}
		_ = json.NewDecoder(pairResp.Body).Decode(&pairStart)
		pairResp.Body.Close()
		if _, err := srv.ApprovePairing(pairStart.PairID); err != nil {
			t.Fatal(err)
		}
		statusResp, err := http.Get(ts.URL + "/gotero/v1/pair/status?id=" + pairStart.PairID)
		if err != nil {
			t.Fatal(err)
		}
		var pairStatus connector.PairingStatusResult
		_ = json.NewDecoder(statusResp.Body).Decode(&pairStatus)
		statusResp.Body.Close()
		token := pairStatus.Token

		// 1. /gotero/v1/import with 100-paper BibTeX payload
		bibPayload, _ := json.Marshal(map[string]any{
			"data": buildBibTeXFile(papers),
			"tags": []string{"ext-bibtex-import"},
		})
		tImp := time.Now()
		req, _ := http.NewRequest(http.MethodPost, ts.URL+"/gotero/v1/import", bytes.NewReader(bibPayload))
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Authorization", "Bearer "+token)
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		body, _ := io.ReadAll(resp.Body)
		resp.Body.Close()
		if resp.StatusCode != 201 {
			t.Fatalf("/gotero/v1/import status=%d body=%s", resp.StatusCode, string(body))
		}
		t.Logf("[PERF] Gotero Capture /gotero/v1/import (100 BibTeX papers): %s", time.Since(tImp).Round(time.Millisecond))

		// 2. /gotero/v1/save with 100 JSON items + notes in a single batch
		jsonItems := make([]map[string]any, 0, len(papers))
		for _, p := range papers {
			jsonItems = append(jsonItems, map[string]any{
				"itemType":         p.ItemType,
				"title":            "[Saved] " + p.Title,
				"creators":         p.Authors,
				"date":             p.Year,
				"DOI":              p.DOI,
				"publicationTitle": p.Container,
				"notes":            []map[string]any{{"note": "<p>Saved note</p>"}},
			})
		}
		savePayload, _ := json.Marshal(map[string]any{
			"items": jsonItems,
			"tags":  []string{"ext-batch-save"},
		})
		tSave := time.Now()
		req2, _ := http.NewRequest(http.MethodPost, ts.URL+"/gotero/v1/save", bytes.NewReader(savePayload))
		req2.Header.Set("Content-Type", "application/json")
		req2.Header.Set("Authorization", "Bearer "+token)
		resp2, err := http.DefaultClient.Do(req2)
		if err != nil {
			t.Fatal(err)
		}
		body2, _ := io.ReadAll(resp2.Body)
		resp2.Body.Close()
		if resp2.StatusCode != 201 {
			t.Fatalf("/gotero/v1/save status=%d body=%s", resp2.StatusCode, string(body2))
		}
		t.Logf("[PERF] Gotero Capture /gotero/v1/save (100 JSON items + 100 notes): %s", time.Since(tSave).Round(time.Millisecond))
	})
}

func Test100Papers_SimultaneousOpen_Tabs_And_PDFPerf(t *testing.T) {
	papers := generate100Papers()
	a, _ := freshApp(t)
	ctx := context.Background()

	// Populate 100 papers + 100 real multi-page PDF attachments in store
	tSeed := time.Now()
	itemDatas := make([]connector.ItemData, 0, 100)
	for _, p := range papers {
		d := connector.ItemData{
			ItemType: p.ItemType,
			Title:    p.Title,
			Creators: p.Authors,
			Extra: map[string]any{
				"date": p.Year,
				"DOI":  p.DOI,
			},
		}
		itemDatas = append(itemDatas, d)
	}
	savedParents, err := a.st.SaveItems(ctx, 1, itemDatas)
	if err != nil {
		t.Fatal(err)
	}
	attDatas := make([]connector.ItemData, 0, 100)
	for i, parent := range savedParents {
		attDatas = append(attDatas, connector.ItemData{
			ItemType:    "attachment",
			ParentItem:  parent.Key,
			Title:       fmt.Sprintf("paper_%03d.pdf", i+1),
			ContentType: "application/pdf",
			LinkMode:    "imported_file",
			Filename:    fmt.Sprintf("paper_%03d.pdf", i+1),
		})
	}
	savedAtts, err := a.st.SaveItems(ctx, 1, attDatas)
	if err != nil {
		t.Fatal(err)
	}
	attIDs := make([]int64, 0, 100)
	for i, att := range savedAtts {
		author := "Author"
		if len(papers[i].Authors) > 0 {
			author = papers[i].Authors[0].LastName
			if author == "" {
				author = papers[i].Authors[0].Name
			}
		}
		pdfBytes := buildSyntheticPDF(papers[i].Title, author, 5)
		if err := a.st.SaveFile(ctx, att.Key, connector.File{
			Data:        pdfBytes,
			ContentType: "application/pdf",
			Filename:    fmt.Sprintf("paper_%03d.pdf", i+1),
		}); err != nil {
			t.Fatal(err)
		}
		id, err := a.st.ItemIDByKey(1, att.Key)
		if err != nil || id == 0 {
			t.Fatalf("att key %s not found", att.Key)
		}
		attIDs = append(attIDs, id)
	}
	t.Logf("[PERF] Seed 100 papers + 100 real 5-page PDFs: %s", time.Since(tSeed).Round(time.Millisecond))

	// 1. Library refresh & search with 100 papers
	tRefresh := time.Now()
	a.refreshLibrary(0)
	t.Logf("[PERF] refreshLibrary (100 papers + 100 attachments): %s", time.Since(tRefresh).Round(100*time.Microsecond))

	tFind := time.Now()
	res, err := a.st.Find(store.QuickConditions(store.ModeTitleCreatorYear, "Transformer"), store.FindOptions{})
	if err != nil {
		t.Fatal(err)
	}
	t.Logf("[PERF] store.Find('Transformer') cold corpus (100 papers): %s (hits=%d)", time.Since(tFind).Round(100*time.Microsecond), len(res.Top))
	tFindWarm := time.Now()
	res2, err := a.st.Find(store.QuickConditions(store.ModeTitleCreatorYear, "Transformer"), store.FindOptions{})
	if err != nil {
		t.Fatal(err)
	}
	t.Logf("[PERF] store.Find('Transformer') warm corpus (100 papers): %s (hits=%d)", time.Since(tFindWarm).Round(100*time.Microsecond), len(res2.Top))

	// 2. Concurrent PDF open & page-0 render across 100 real PDFs (8 concurrent workers)
	tConc := time.Now()
	var concWG sync.WaitGroup
	concErrs := make(chan error, 100)
	sem := make(chan struct{}, 8)
	for i, att := range savedAtts {
		i, key := i, att.Key
		concWG.Add(1)
		sem <- struct{}{}
		go func() {
			defer concWG.Done()
			defer func() { <-sem }()
			doc, dispose, err := a.openNativeDocument(key)
			if err != nil {
				concErrs <- fmt.Errorf("open doc %d: %w", i, err)
				return
			}
			defer func() {
				_ = doc.Close()
				if dispose != nil {
					dispose()
				}
			}()
			if doc.PageCount() != 5 {
				concErrs <- fmt.Errorf("doc %d pages=%d want 5", i, doc.PageCount())
				return
			}
			sz, err := doc.Size(0)
			if err != nil {
				concErrs <- err
				return
			}
			w, h := int(sz.W), int(sz.H)
			dst := image.NewRGBA(image.Rect(0, 0, w, h))
			if err := doc.Render(ctx, pdfapi.RenderRequest{Page: 0, Scale: 1}, dst); err != nil {
				concErrs <- fmt.Errorf("render doc %d: %w", i, err)
				return
			}
		}()
	}
	concWG.Wait()
	close(concErrs)
	for err := range concErrs {
		t.Error(err)
	}
	t.Logf("[PERF] Concurrent open+render page 0 of 100 real PDFs (8 workers): %s (%.2fms/pdf)",
		time.Since(tConc).Round(time.Millisecond), float64(time.Since(tConc).Milliseconds())/100.0)

	// 3. Open 100 tabs simultaneously in App with real pdfengine
	tt := ui.NewTester(a.rootView, 1440, 900)
	tt.Frame()
	baseGoroutines := runtime.NumGoroutine()
	tOpenAll := time.Now()
	openDurs := make([]time.Duration, 0, 100)
	for _, attID := range attIDs {
		tOne := time.Now()
		a.openTab(attID)
		openDurs = append(openDurs, time.Since(tOne))
	}
	totalOpen := time.Since(tOpenAll)
	openPs := percentiles(append([]time.Duration(nil), openDurs...), 0.50, 0.95, 0.99)
	t.Logf("[PERF] Open 100 real PDF tabs sequentially: total=%s, p50=%s, p95=%s, p99=%s",
		totalOpen.Round(time.Millisecond), openPs[0].Round(100*time.Microsecond), openPs[1].Round(100*time.Microsecond), openPs[2].Round(100*time.Microsecond))

	// Wait for active 100th tab to render first page
	if !waitActivePage(tt, a, 5*time.Second) {
		t.Fatalf("active tab #100 failed to render first page")
	}

	loadedCount := 0
	for _, tab := range a.tabs().list {
		if tab.loaded() {
			loadedCount++
		}
	}
	goroutinesAfter100 := runtime.NumGoroutine()
	t.Logf("[MEM/STATE] 100 tabs open: totalTabs=%d, loadedReaders=%d, goroutines=%d (delta=%+d) | %s",
		len(a.tabs().list), loadedCount, goroutinesAfter100, goroutinesAfter100-baseGoroutines, memLine("after-100-tabs"))

	// 4. Measure UI frame time with 100 open tabs (top strip & vertical rail)
	topFrames := frameTimes(t, tt, 30)
	topPs := percentiles(topFrames, 0.50, 0.95)
	t.Logf("[PERF] UI Frame time with 100 tabs (top bar): p50=%s, p95=%s",
		topPs[0].Round(10*time.Microsecond), topPs[1].Round(10*time.Microsecond))

	_ = a.st.SetPref(prefTabsPlacement, "left")
	if !a.tabsVertical() {
		t.Fatal("expected tabsVertical() == true after setting prefTabsPlacement=left")
	}
	railFrames := frameTimes(t, tt, 30)
	railPs := percentiles(railFrames, 0.50, 0.95)
	t.Logf("[PERF] UI Frame time with 100 tabs (vertical rail): p50=%s, p95=%s",
		railPs[0].Round(10*time.Microsecond), railPs[1].Round(10*time.Microsecond))

	// 5. Measure tab switching across 20 distant tabs (hits unloaded tabs & reloads)
	switchDurs := make([]time.Duration, 0, 20)
	for i := 0; i < 20; i++ {
		target := a.tabs().list[(i*5)%len(a.tabs().list)]
		tsw := time.Now()
		a.selectTab(target)
		if !waitActivePage(tt, a, 3*time.Second) {
			t.Fatalf("switched tab %s failed to render", target.key)
		}
		switchDurs = append(switchDurs, time.Since(tsw))
	}
	swPs := percentiles(append([]time.Duration(nil), switchDurs...), 0.50, 0.95)
	t.Logf("[PERF] Switch across 20 unloaded tabs (to first rendered page): p50=%s, p95=%s",
		swPs[0].Round(100*time.Microsecond), swPs[1].Round(100*time.Microsecond))

	// 6. Measure restoreTabSession with 100 saved tabs
	a.closeAllTabs()
	tRestore := time.Now()
	a.restoreTabSession()
	restoreDur := time.Since(tRestore)
	t.Logf("[PERF] restoreTabSession (100 tabs): %s (restored=%d)", restoreDur.Round(100*time.Microsecond), len(a.tabs().list))

	// 7. Measure simultaneous batch open (a.openTabs with all 100 real PDFs at once)
	a.closeAllTabs()
	tBatchOpen := time.Now()
	a.openTabs(attIDs)
	batchOpenDur := time.Since(tBatchOpen)
	if !waitActivePage(tt, a, 5*time.Second) {
		t.Fatalf("batch-opened active tab failed to render first page")
	}
	batchRenderDur := time.Since(tBatchOpen)
	batchLoaded := 0
	for _, tab := range a.tabs().list {
		if tab.loaded() {
			batchLoaded++
		}
	}
	t.Logf("[PERF] Simultaneous batch openTabs(100 PDFs): open=%s, to-first-page-render=%s, tabs=%d, eagerLoaded=%d",
		batchOpenDur.Round(100*time.Microsecond), batchRenderDur.Round(100*time.Microsecond), len(a.tabs().list), batchLoaded)
	if len(a.tabs().list) != 100 || batchLoaded != 1 {
		t.Errorf("batch openTabs state: tabs=%d eagerLoaded=%d, want 100 / 1", len(a.tabs().list), batchLoaded)
	}
	// Verify switching to a lazy tab (#1) loads and renders cleanly on demand
	a.selectTab(a.tabs().list[0])
	if !waitActivePage(tt, a, 3*time.Second) {
		t.Fatalf("lazy tab #1 failed to load and render on switch")
	}

	// Keep compiler happy if pdfengine import used directly
	var _ pdfapi.Engine = pdfengine.Engine{}
	sort.Slice(openDurs, func(i, j int) bool { return openDurs[i] < openDurs[j] })
}

func TestOpenTabsLazyOpenedOnceAndBrokenLast(t *testing.T) {
	a, _ := freshApp(t)
	ctx := context.Background()
	savedP, err := a.st.SaveItems(ctx, 1, []connector.ItemData{
		{ItemType: "journalArticle", Title: "Valid Paper 1"},
		{ItemType: "journalArticle", Title: "Valid Paper 2"},
		{ItemType: "journalArticle", Title: "Corrupt Paper 3"},
	})
	if err != nil {
		t.Fatal(err)
	}
	savedA, err := a.st.SaveItems(ctx, 1, []connector.ItemData{
		{ItemType: "attachment", ParentItem: savedP[0].Key, Title: "p1.pdf", ContentType: "application/pdf", LinkMode: "imported_file", Filename: "p1.pdf"},
		{ItemType: "attachment", ParentItem: savedP[1].Key, Title: "p2.pdf", ContentType: "application/pdf", LinkMode: "imported_file", Filename: "p2.pdf"},
		{ItemType: "attachment", ParentItem: savedP[2].Key, Title: "p3.pdf", ContentType: "application/pdf", LinkMode: "imported_file", Filename: "p3.pdf"},
	})
	if err != nil {
		t.Fatal(err)
	}
	validPDF := buildSyntheticPDF("Valid", "Author", 2)
	if err := a.st.SaveFile(ctx, savedA[0].Key, connector.File{Data: validPDF, ContentType: "application/pdf", Filename: "p1.pdf"}); err != nil {
		t.Fatal(err)
	}
	if err := a.st.SaveFile(ctx, savedA[1].Key, connector.File{Data: validPDF, ContentType: "application/pdf", Filename: "p2.pdf"}); err != nil {
		t.Fatal(err)
	}
	// Write corrupt bytes for the 3rd PDF so openNativeDocument fails on loadTab.
	if err := a.st.SaveFile(ctx, savedA[2].Key, connector.File{Data: []byte("not a valid pdf"), ContentType: "application/pdf", Filename: "p3.pdf"}); err != nil {
		t.Fatal(err)
	}

	id1, _ := a.st.ItemIDByKey(1, savedA[0].Key)
	id2, _ := a.st.ItemIDByKey(1, savedA[1].Key)
	id3, _ := a.st.ItemIDByKey(1, savedA[2].Key)

	a.openTabs([]int64{id1, id2, id3})
	ts := a.tabs()
	if len(ts.list) != 2 {
		t.Fatalf("expected corrupt last tab removed leaving 2 valid tabs, got %d", len(ts.list))
	}
	if ts.cur == nil || ts.cur.att != id2 || !ts.cur.openedOnce {
		t.Fatalf("expected fallback active tab id2 with openedOnce=true, got cur=%+v", ts.cur)
	}
	if ts.list[0].openedOnce {
		t.Fatalf("lazy tab id1 should not have openedOnce before activation")
	}
	a.selectTab(ts.list[0])
	if !ts.list[0].openedOnce {
		t.Fatalf("lazy tab id1 must set openedOnce=true upon first selectTab load")
	}
}

func TestOnCaptureItemsSavedPrimaryKeyPreserved(t *testing.T) {
	a, _ := freshApp(t)
	st := a.captureState()
	// Hold refreshPending=true so both notifications coalesce before UI drains.
	st.mu.Lock()
	st.refreshPending = true
	st.mu.Unlock()

	a.onCaptureItemsSaved([]connector.Item{
		{Key: "MAIN0001", Data: connector.ItemData{ItemType: "journalArticle", Title: "Primary Paper"}},
	})
	a.onCaptureItemsSaved([]connector.Item{
		{Key: "NOTE0001", Data: connector.ItemData{ItemType: connector.ItemTypeNote, ParentItem: "MAIN0001", Note: "<p>note</p>"}},
	})
	a.onCaptureItemsSaved([]connector.Item{
		{Key: "ATT00001", Data: connector.ItemData{ItemType: connector.ItemTypeAttachment, ParentItem: "MAIN0001", Title: "paper.pdf"}},
	})

	st.mu.Lock()
	gotKey := st.refreshKeepKey
	gotCount := st.refreshCount
	st.refreshPending = false
	st.mu.Unlock()

	if gotKey != "MAIN0001" {
		t.Fatalf("refreshKeepKey = %q, want MAIN0001 (child note/attachment must not overwrite primary key)", gotKey)
	}
	if gotCount != 1 {
		t.Fatalf("refreshCount = %d, want 1", gotCount)
	}
}
