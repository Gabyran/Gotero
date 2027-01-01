package app

import "gotero/internal/connector"

func bibSample(itemType, title string, people []connector.Creator, tag string, fields map[string]any) []connector.Item {
	url, _ := fields["url"].(string)
	data := connector.ItemData{ItemType: itemType, Title: title, Creators: people, URL: url, Extra: fields}
	if tag != "" {
		data.Tags = []connector.Tag{{Tag: tag}}
	}
	return []connector.Item{{Data: data}}
}

func bibAuthors(names ...[2]string) []connector.Creator {
	out := make([]connector.Creator, 0, len(names))
	for _, name := range names {
		out = append(out, connector.Creator{CreatorType: "author", FirstName: name[0], LastName: name[1]})
	}
	return out
}

func bibEditors(names ...[2]string) []connector.Creator {
	out := bibAuthors(names...)
	for i := range out {
		out[i].CreatorType = "editor"
	}
	return out
}

var bibFieldSamples = map[string][]connector.Item{
	"journalArticle": bibSample("journalArticle", "Deep learning",
		bibAuthors([2]string{"Yann", "LeCun"}, [2]string{"Yoshua", "Bengio"}, [2]string{"Geoffrey", "Hinton"}), "neural networks",
		map[string]any{
			"citationKey": "lecun2015", "publicationTitle": "Nature", "date": "2015-05-28", "volume": "521", "issue": "7553", "pages": "436–444",
			"DOI": "10.1038/nature14539", "ISSN": "1476-4687", "url": "https://www.nature.com/articles/nature14539", "language": "en",
			"abstractNote": "Deep learning allows computational models that are composed of multiple processing layers to learn representations of data.",
		}),
	"conferencePaper": bibSample("conferencePaper", "U-Net: Convolutional Networks for Biomedical Image Segmentation",
		append(bibAuthors([2]string{"Olaf", "Ronneberger"}, [2]string{"Philipp", "Fischer"}, [2]string{"Thomas", "Brox"}),
			bibEditors([2]string{"Nassir", "Navab"}, [2]string{"Joachim", "Hornegger"})...), "segmentation",
		map[string]any{
			"citationKey": "ronneberger2015", "proceedingsTitle": "Medical Image Computing and Computer-Assisted Intervention", "date": "2015-10",
			"volume": "9351", "series": "Lecture Notes in Computer Science", "pages": "234–241", "publisher": "Springer", "eventPlace": "Munich, Germany",
			"DOI": "10.1007/978-3-319-24574-4_28", "ISBN": "978-3-319-24573-7", "url": "https://arxiv.org/abs/1505.04597", "language": "en",
			"abstractNote": "There is large consent that successful training of deep networks requires many thousand annotated training samples.",
		}),
	"book": bibSample("book", "The Elements of Statistical Learning",
		bibAuthors([2]string{"Trevor", "Hastie"}, [2]string{"Robert", "Tibshirani"}, [2]string{"Jerome", "Friedman"}), "statistics",
		map[string]any{
			"citationKey": "hastie2009", "publisher": "Springer", "place": "New York", "date": "2009", "series": "Springer Series in Statistics",
			"DOI": "10.1007/978-0-387-84858-7", "ISBN": "978-0-387-84857-0", "url": "https://hastie.su.domains/ElemStatLearn/", "language": "en",
		}),
	"bookSection": bibSample("bookSection", "Learning internal representations by error propagation",
		append(bibAuthors([2]string{"David", "Rumelhart"}, [2]string{"Geoffrey", "Hinton"}, [2]string{"Ronald", "Williams"}),
			bibEditors([2]string{"David", "Rumelhart"}, [2]string{"James", "McClelland"})...), "backpropagation",
		map[string]any{
			"citationKey": "rumelhart1986", "bookTitle": "Parallel Distributed Processing", "publisher": "MIT Press", "place": "Cambridge, MA",
			"date": "1986", "volume": "1", "pages": "318–362", "language": "en",
		}),
	"thesis": bibSample("thesis", "An Algebra for Theoretical Genetics", bibAuthors([2]string{"Claude", "Shannon"}), "genetics",
		map[string]any{
			"citationKey": "shannon1940", "university": "Massachusetts Institute of Technology", "place": "Cambridge, MA", "date": "1940", "language": "en",
		}),
	"report": bibSample("report", "The PageRank Citation Ranking: Bringing Order to the Web",
		bibAuthors([2]string{"Lawrence", "Page"}, [2]string{"Sergey", "Brin"}, [2]string{"Rajeev", "Motwani"}, [2]string{"Terry", "Winograd"}), "web search",
		map[string]any{
			"citationKey": "page1999", "institution": "Stanford InfoLab", "reportNumber": "1999-66", "place": "Stanford, CA", "date": "1999-11",
			"url": "http://ilpubs.stanford.edu:8090/422/", "language": "en",
		}),
	"other": bibSample("preprint", "Layer Normalization",
		bibAuthors([2]string{"Jimmy Lei", "Ba"}, [2]string{"Jamie Ryan", "Kiros"}, [2]string{"Geoffrey", "Hinton"}), "normalization",
		map[string]any{
			"citationKey": "ba2016", "date": "2016-07-21", "DOI": "10.48550/arXiv.1607.06450", "url": "https://arxiv.org/abs/1607.06450", "language": "en",
			"abstractNote": "Training state-of-the-art, deep neural networks is computationally expensive.",
		}),
}
