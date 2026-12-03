package citavi

import (
	"context"
	"encoding/json"
	"reflect"
	"testing"

	"gotero/internal/translate/native"
)

const sample = `<?xml version="1.0" encoding="utf-8"?>
<CitaviExchangeData Version="5.0.0.0">
 <Categories>
  <Category id="c1"><Name>History</Name></Category>
  <Category id="c2"><Name>Modern</Name></Category>
 </Categories>
 <CategoryCatgories>
  <OnetoN>c1;c2</OnetoN>
 </CategoryCatgories>
 <Persons>
  <Person id="p1"><LastName>Doe</LastName><FirstName>John</FirstName></Person>
  <Person id="p2"><LastName>Roe</LastName><FirstName>Jane</FirstName><MiddleName>Q</MiddleName></Person>
 </Persons>
 <Periodicals>
  <Periodical id="per1"><Name>Journal of Tests</Name><ISSN>1234-5678</ISSN><StandardAbbreviation>J. Tests</StandardAbbreviation></Periodical>
 </Periodicals>
 <Publishers>
  <Publisher id="pub1"><Name>Test Press</Name></Publisher>
 </Publishers>
 <Keywords>
  <Keyword id="k1"><Name>testing</Name></Keyword>
  <Keyword id="k2"><Name>Go</Name></Keyword>
 </Keywords>
 <References>
  <Reference id="r1">
   <ReferenceType>Book</ReferenceType>
   <Title>A Book</Title>
   <Subtitle>On Testing</Subtitle>
   <Year>2019</Year>
   <PlaceOfPublication>Berlin</PlaceOfPublication>
   <PageRange>1-100</PageRange>
   <PageCount>100</PageCount>
   <BibTeXKey>doe2019</BibTeXKey>
   <Notes>Some note</Notes>
  </Reference>
  <Reference id="r2">
   <ReferenceType>JournalArticle</ReferenceType>
   <Title>An Article</Title>
   <PeriodicalID>per1</PeriodicalID>
   <Volume>12</Volume>
   <Number>3</Number>
   <DOI>10.1/test</DOI>
   <DateForSorting>2020-05-01</DateForSorting>
   <PageRange>10-20</PageRange>
  </Reference>
  <Reference id="r3">
   <ReferenceType>Contribution</ReferenceType>
   <Title>A Chapter</Title>
   <PageRange>5-9</PageRange>
  </Reference>
 </References>
 <ReferenceAuthors>
  <OnetoN>r1;p1</OnetoN>
  <OnetoN>r2;p2</OnetoN>
 </ReferenceAuthors>
 <ReferenceEditors>
  <OnetoN>r3;p1</OnetoN>
 </ReferenceEditors>
 <ReferencePublishers>
  <OnetoN>r1;pub1</OnetoN>
 </ReferencePublishers>
 <ReferenceKeywords>
  <OnetoN>r1;k1;k2</OnetoN>
 </ReferenceKeywords>
 <ReferenceReferences>
  <OnetoN>r1;r3</OnetoN>
 </ReferenceReferences>
 <KnowledgeItem id="ki1">
  <ReferenceID>r2</ReferenceID>
  <CoreStatement>Key finding</CoreStatement>
  <Text>Some quoted text</Text>
  <PageRange>15</PageRange>
 </KnowledgeItem>
 <Locations>
  <Location><ReferenceID>r1</ReferenceID><Address>http://example.com/book</Address></Location>
  <Location><ReferenceID>r1</ReferenceID><CallNumber>QA 76</CallNumber><LibraryID>lib1</LibraryID></Location>
 </Locations>
 <Libraries><Library id="lib1"><Name>Test Library</Name></Library></Libraries>
 <Groups><Group id="g1"><Name>Reading</Name></Group></Groups>
 <ReferenceGroups><OnetoN>r1;g1</OnetoN></ReferenceGroups>
 <TaskItems><TaskItem><Name>Read it</Name><DueDate>2020-01-01</DueDate></TaskItem></TaskItems>
 <ReferenceCategories><OnetoN>r1;c2</OnetoN></ReferenceCategories>
</CitaviExchangeData>`

func TestDetect(t *testing.T) {
	if !detect(sample) {
		t.Fatal("detect returned false")
	}
	if detect("<records><record/></records>") {
		t.Fatal("detect returned true for unrelated input")
	}
}

func TestImport(t *testing.T) {
	out, err := importData(context.Background(), native.ImportInput{Text: sample})
	if err != nil {
		t.Fatal(err)
	}
	if len(out.Items) != 6 {
		t.Fatalf("got %d items", len(out.Items))
	}
	book := out.Items[0]
	check(t, book, "itemType", "book")
	check(t, book, "title", "A Book: On Testing")
	check(t, book, "date", "2019")
	check(t, book, "place", "Berlin")
	check(t, book, "publisher", "Test Press")
	check(t, book, "numPages", "100")
	check(t, book, "extra", "Citation Key: doe2019")
	check(t, book, "callNumber", "QA 76")
	check(t, book, "libraryCatalog", "Test Library")
	check(t, book, "creators", []any{map[string]any{"firstName": "John", "lastName": "Doe", "creatorType": "author"}})
	check(t, book, "tags", []any{
		map[string]any{"tag": "testing", "type": 1},
		map[string]any{"tag": "Go", "type": 1},
		map[string]any{"tag": "Reading", "type": 1},
	})
	check(t, out.Items[1], "itemType", "note")
	check(t, out.Items[1], "note", "Some note")
	check(t, out.Items[1], "parentItem", book["key"])

	article := out.Items[2]
	check(t, article, "itemType", "journalArticle")
	check(t, article, "title", "An Article")
	check(t, article, "publicationTitle", "Journal of Tests")
	check(t, article, "journalAbbreviation", "J. Tests")
	check(t, article, "ISSN", "1234-5678")
	check(t, article, "volume", "12")
	check(t, article, "issue", "3")
	check(t, article, "DOI", "10.1/test")
	check(t, article, "date", "2020-05-01")
	check(t, article, "pages", "10-20")
	check(t, article, "creators", []any{map[string]any{"firstName": "Jane Q", "lastName": "Roe", "creatorType": "author"}})
	check(t, out.Items[3], "itemType", "note")
	check(t, out.Items[3], "note", "<h1>Key finding</h1>\n<p>Some quoted text</p>\n<i>15</i>")
	check(t, out.Items[3], "parentItem", article["key"])

	chapter := out.Items[4]
	check(t, chapter, "itemType", "bookSection")
	check(t, chapter, "title", "A Chapter")
	check(t, chapter, "pages", "5-9")
	check(t, chapter, "bookTitle", "A Book: On Testing")
	check(t, chapter, "place", "Berlin")
	check(t, chapter, "publisher", "Test Press")
	check(t, chapter, "creators", []any{
		map[string]any{"firstName": "John", "lastName": "Doe", "creatorType": "editor"},
		map[string]any{"firstName": "John", "lastName": "Doe", "creatorType": "bookAuthor"},
	})

	task := out.Items[5]
	check(t, task, "itemType", "note")
	check(t, task, "note", "<h1>Read it until 2020-01-01</h1>")

	if len(out.Attachments) != 1 {
		t.Fatalf("got %d attachments", len(out.Attachments))
	}
	att := out.Attachments[0]
	if att.ParentKey != book["key"] || att.URL != "http://example.com/book" {
		t.Fatalf("attachment %+v", att)
	}
	if len(out.Collections) != 1 {
		t.Fatalf("got %d collections", len(out.Collections))
	}
	root := out.Collections[0]
	if root.Name != "1 History" {
		t.Errorf("collection name: %q", root.Name)
	}
	if len(root.Children) != 1 || root.Children[0].Name != "1.1 Modern" {
		t.Fatalf("children: %#v", root.Children)
	}
	if len(root.Children[0].Items) != 1 || root.Children[0].Items[0] != book["key"] {
		t.Errorf("collection items: %#v want %v", root.Children[0].Items, book["key"])
	}
}

func check(t *testing.T, item map[string]any, field string, want any) {
	t.Helper()
	got, _ := json.Marshal(item[field])
	expected, _ := json.Marshal(want)
	if !reflect.DeepEqual(got, expected) {
		t.Errorf("%s: got %s want %s", field, got, expected)
	}
}
