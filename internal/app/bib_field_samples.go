package app

import "gotero/internal/translate"

func bibSample(itemType, title string, people []any, tag string, fields map[string]string) translate.Item {
	item := translate.Item{"itemType": itemType, "title": title, "creators": people, "tags": []any{map[string]any{"tag": tag}}}
	for name, value := range fields {
		item[name] = value
	}
	return item
}

func bibPeople(role string, names ...[2]string) []any {
	out := make([]any, 0, len(names))
	for _, name := range names {
		out = append(out, map[string]any{"creatorType": role, "firstName": name[0], "lastName": name[1]})
	}
	return out
}

var bibFieldSamples = map[string]translate.Item{
	"journalArticle": bibSample("journalArticle", "Deep learning",
		bibPeople("author", [2]string{"Yann", "LeCun"}, [2]string{"Yoshua", "Bengio"}, [2]string{"Geoffrey", "Hinton"}), "neural networks",
		map[string]string{
			"citationKey": "lecun2015", "publicationTitle": "Nature", "date": "2015-05-28", "volume": "521", "issue": "7553", "pages": "436–444",
			"DOI": "10.1038/nature14539", "ISSN": "1476-4687", "url": "https://www.nature.com/articles/nature14539", "language": "en",
			"abstractNote": "Deep learning allows computational models that are composed of multiple processing layers to learn representations of data.",
			"extra":        "Read before the seminar",
		}),
	"conferencePaper": bibSample("conferencePaper", "U-Net: Convolutional Networks for Biomedical Image Segmentation",
		append(bibPeople("author", [2]string{"Olaf", "Ronneberger"}, [2]string{"Philipp", "Fischer"}, [2]string{"Thomas", "Brox"}),
			bibPeople("editor", [2]string{"Nassir", "Navab"}, [2]string{"Joachim", "Hornegger"})...), "segmentation",
		map[string]string{
			"citationKey": "ronneberger2015", "proceedingsTitle": "Medical Image Computing and Computer-Assisted Intervention", "date": "2015-10",
			"volume": "9351", "seriesNumber": "9351", "series": "Lecture Notes in Computer Science", "pages": "234–241", "publisher": "Springer",
			"eventPlace": "Munich, Germany", "DOI": "10.1007/978-3-319-24574-4_28", "ISBN": "978-3-319-24573-7",
			"url": "https://arxiv.org/abs/1505.04597", "language": "en",
			"abstractNote": "There is large consent that successful training of deep networks requires many thousand annotated training samples.",
			"extra":        "Read before the seminar",
		}),
	"book": bibSample("book", "A Short Book of Graphs",
		append(bibPeople("author", [2]string{"Jane", "Doe"}), bibPeople("editor", [2]string{"John", "Roe"})...), "graphs",
		map[string]string{
			"citationKey": "doe2009", "publisher": "Example Press", "place": "New York", "date": "2009-03", "volume": "2", "series": "Short Books",
			"seriesNumber": "14", "DOI": "10.1000/book", "ISBN": "978-0-00-000000-2", "url": "https://example.org/graphs", "language": "en",
			"abstractNote": "An introduction to graphs.", "extra": "Read before the seminar",
		}),
	"bookSection": bibSample("bookSection", "Walking Along Paths",
		append(bibPeople("author", [2]string{"Jane", "Doe"}), bibPeople("editor", [2]string{"John", "Roe"})...), "paths",
		map[string]string{
			"citationKey": "doe2010", "bookTitle": "A Short Book of Graphs", "publisher": "Example Press", "place": "New York", "date": "2010-03",
			"volume": "2", "series": "Short Books", "seriesNumber": "14", "pages": "31–58", "DOI": "10.1000/book.3", "ISBN": "978-0-00-000000-2",
			"url": "https://example.org/graphs/3", "language": "en", "abstractNote": "How to walk a graph without getting lost.",
			"extra": "Read before the seminar",
		}),
	"thesis": bibSample("thesis", "Counting Paths in Large Graphs", bibPeople("author", [2]string{"Jane", "Doe"}), "paths",
		map[string]string{
			"citationKey": "doe2007", "university": "Example University", "place": "Cambridge", "date": "2007-06", "DOI": "10.1000/thesis",
			"ISBN": "978-0-00-000000-2", "url": "https://example.org/thesis", "language": "en",
			"abstractNote": "Ways to count paths when the graph does not fit in memory.", "extra": "Read before the seminar",
		}),
	"report": bibSample("report", "Measuring Graph Libraries", bibPeople("author", [2]string{"Jane", "Doe"}, [2]string{"John", "Roe"}), "benchmarks",
		map[string]string{
			"citationKey": "doe2012", "institution": "Example Institute", "reportNumber": "2012-08", "place": "Cambridge", "date": "2012-08",
			"pages": "1–24", "DOI": "10.1000/report", "ISBN": "978-0-00-000000-2", "url": "https://example.org/report", "language": "en",
			"abstractNote": "Six graph libraries on the same machine.", "extra": "Read before the seminar",
		}),
	"other": bibSample("encyclopediaArticle", "Graph",
		append(bibPeople("author", [2]string{"Jane", "Doe"}), bibPeople("editor", [2]string{"John", "Roe"})...), "graphs",
		map[string]string{
			"citationKey": "doe2014", "encyclopediaTitle": "Example Encyclopedia", "publisher": "Example Press", "place": "New York", "date": "2014-09",
			"volume": "3", "seriesNumber": "14", "series": "Reference Books", "pages": "112–115", "DOI": "10.1000/entry", "ISBN": "978-0-00-000000-2",
			"ISSN": "0000-0019", "url": "https://example.org/graph", "language": "en", "abstractNote": "Points, and the lines between them.",
			"extra": "Read before the seminar",
		}),
}
