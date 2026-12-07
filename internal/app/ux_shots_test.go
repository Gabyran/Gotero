package app

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"image"
	"image/png"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"gotero/internal/autobib"
	"gotero/internal/citations"
	"gotero/internal/connector"
	"gotero/internal/i18n"
	"gotero/internal/importer"
	"gotero/internal/jrank"
	"gotero/internal/reader"
	"gotero/internal/store"
	"gotero/internal/sync"
	"gotero/internal/termbase"
	"gotero/internal/vocab"
	"gotero/internal/webcapture"
)

func uxShotScale() float32 {
	raw := strings.TrimSpace(os.Getenv("GOTERO_UX_SHOTS_SCALE"))
	if raw == "" {
		return 2
	}
	v, err := strconv.ParseFloat(raw, 32)
	if err != nil || v <= 0 {
		return 2
	}
	return float32(v)
}

func uxNewTester(t *testing.T, view func(), w, h float32) *ui.Tester {
	t.Helper()
	tt := newV1Tester(t, view, w, h)
	tt.SetScale(uxShotScale())
	return tt
}

func uxShotIsEn() bool {
	return i18n.Normalize(os.Getenv("GOTERO_UX_SHOTS_LOCALE")) == i18n.EnUS
}

func uxShotsOutDir(t *testing.T) string {
	t.Helper()
	dir := strings.TrimSpace(os.Getenv("GOTERO_UX_SHOTS_DIR"))
	if dir == "" {
		dir = filepath.Join("..", "..", "screenshots")
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	return dir
}

func uxColorCount(img *image.RGBA) int {
	seen := make(map[uint32]struct{}, 64)
	b := img.Bounds()
	for y := b.Min.Y; y < b.Max.Y; y += 6 {
		for x := b.Min.X; x < b.Max.X; x += 6 {
			p := img.RGBAAt(x, y)
			seen[uint32(p.R)<<16|uint32(p.G)<<8|uint32(p.B)] = struct{}{}
			if len(seen) >= 24 {
				return len(seen)
			}
		}
	}
	return len(seen)
}

func uxWriteShot(t *testing.T, tt *ui.Tester, dir, name string) {
	t.Helper()
	tt.Frame()
	img := tt.Image()
	if img == nil {
		t.Fatalf("no frame rendered for %s", name)
	}
	if n := uxColorCount(img); n < 12 {
		t.Fatalf("%s looks blank (only %d sampled colors)", name, n)
	}
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		t.Fatal(err)
	}
	if buf.Len() < 2000 {
		t.Fatalf("%s PNG suspiciously tiny (%d bytes)", name, buf.Len())
	}
	outPath := filepath.Join(dir, name)
	if err := os.WriteFile(outPath, buf.Bytes(), 0o644); err != nil {
		t.Fatal(err)
	}
}

func uxWaitReaderPage(t *testing.T, r *nativeReader, tt *ui.Tester, page int) {
	t.Helper()
	deadline := time.Now().Add(20 * time.Second)
	for time.Now().Before(deadline) {
		tt.Frame()
		if r.layout != nil && r.bmps[r.pageRequest(page).Key()] != nil {
			settle(tt, 3)
			return
		}
		time.Sleep(5 * time.Millisecond)
	}
	t.Fatalf("reader page %d did not finish rendering", page)
}

func uxFixtureApp(t *testing.T) (*App, map[string]int64, int64) {
	t.Helper()
	en := uxShotIsEn()
	a, _ := freshApp(t)
	if en {
		_ = a.st.SetPref(prefUILanguage, i18n.EnUS)
	}
	ctx := context.Background()
	lib := sync.Library{Type: sync.UserLibrary, ID: 1}
	put := func(typ sync.ObjectType, key string, data map[string]any) {
		t.Helper()
		if err := a.st.PutObject(ctx, lib, typ, &sync.Object{
			Key:     key,
			Version: 5,
			Synced:  true,
			Data:    data,
		}); err != nil {
			t.Fatal(err)
		}
	}

	if en {
		put(sync.TypeCollection, "UXCOLNLP", map[string]any{"name": "Natural Language Processing", "parentCollection": false})
		put(sync.TypeCollection, "UXCOLMED", map[string]any{"name": "Medical Imaging", "parentCollection": false})
		put(sync.TypeCollection, "UXCOLSOC", map[string]any{"name": "Computational Social Science", "parentCollection": false})
		put(sync.TypeCollection, "UXCOLREV", map[string]any{"name": "Deep Reading", "parentCollection": false})
	} else {
		put(sync.TypeCollection, "UXCOLNLP", map[string]any{"name": "自然语言处理", "parentCollection": false})
		put(sync.TypeCollection, "UXCOLMED", map[string]any{"name": "医学影像分析", "parentCollection": false})
		put(sync.TypeCollection, "UXCOLSOC", map[string]any{"name": "计算社会科学", "parentCollection": false})
		put(sync.TypeCollection, "UXCOLREV", map[string]any{"name": "精读与综述", "parentCollection": false})
	}

	type uxItemDef struct {
		key, itemType, title, pub, date, doi, abs, extra string
		creators                                         []any
		collections                                      []any
		tags                                             []any
	}
	var items []uxItemDef
	if en {
		items = []uxItemDef{
			{
				key:         "UXITEM01",
				itemType:    "journalArticle",
				title:       "Attention Is All You Need",
				pub:         "Nature Machine Intelligence",
				date:        "2023",
				doi:         "10.1038/s42256-023-00101-x",
				abs:         "The dominant sequence transduction models rely on recurrent or convolutional architectures. We propose the Transformer, built solely on self-attention mechanisms for long-range context modeling.",
				extra:       "citation-key: vaswani2023attention\nrate: 5\nremark: Core baseline; check Eqs. (1)-(3)",
				creators:    []any{map[string]any{"creatorType": "author", "lastName": "Vaswani", "firstName": "Ashish"}, map[string]any{"creatorType": "author", "lastName": "Shazeer", "firstName": "Noam"}},
				collections: []any{"UXCOLNLP", "UXCOLREV"},
				tags:        []any{map[string]any{"tag": "/Deep Read"}, map[string]any{"tag": "#Model/Transformer"}, map[string]any{"tag": "Method/Baseline"}},
			},
			{
				key:         "UXITEM02",
				itemType:    "journalArticle",
				title:       "Multi-Scale Residual Networks for Medical Imaging",
				pub:         "IEEE Transactions on Medical Imaging",
				date:        "2024",
				doi:         "10.1109/TMI.2024.00128",
				abs:         "A systematic review of multi-scale residual encoder architectures for CT and MRI segmentation, few-shot generalization strategies, and clinical diagnostic deployment.",
				extra:       "citation-key: zhang2024imaging\nrate: 5\nremark: Clean ablation in Sec. 3.2",
				creators:    []any{map[string]any{"creatorType": "author", "lastName": "Zhang", "firstName": "Ming"}, map[string]any{"creatorType": "author", "lastName": "Li", "firstName": "Hua"}},
				collections: []any{"UXCOLMED", "UXCOLREV"},
				tags:        []any{map[string]any{"tag": "/Read"}, map[string]any{"tag": "#Domain/Medical Imaging"}, map[string]any{"tag": "Survey"}},
			},
			{
				key:         "UXITEM03",
				itemType:    "journalArticle",
				title:       "Retrieval-Augmented Generation for Knowledge-Intensive NLP",
				pub:         "IEEE Transactions on Pattern Analysis and Machine Intelligence",
				date:        "2022",
				doi:         "10.1109/TPAMI.2022.3496517",
				abs:         "We explore a general-purpose fine-tuning recipe for retrieval-augmented generation combining parametric memory and non-parametric dense retrieval.",
				extra:       "citation-key: lewis2022rag\nrate: 4\nremark: Reference architecture for external KB",
				creators:    []any{map[string]any{"creatorType": "author", "lastName": "Lewis", "firstName": "Patrick"}},
				collections: []any{"UXCOLNLP"},
				tags:        []any{map[string]any{"tag": "/Reading"}, map[string]any{"tag": "#Model/RAG"}, map[string]any{"tag": "Method/Retrieval"}},
			},
			{
				key:         "UXITEM04",
				itemType:    "journalArticle",
				title:       "Bilingual Terminology Alignment in Academic Translation",
				pub:         "Computational Linguistics",
				date:        "2025",
				doi:         "10.1162/coli_a_00512",
				abs:         "Presents a glossary-constrained, paragraph-cached translation strategy for bilingual scholarly reading that significantly improves domain term consistency.",
				extra:       "citation-key: chen2025term\nrate: 4\nremark: Terminology consistency constraints",
				creators:    []any{map[string]any{"creatorType": "author", "lastName": "Chen", "firstName": "Xue"}, map[string]any{"creatorType": "author", "lastName": "Wang", "firstName": "Qiang"}},
				collections: []any{"UXCOLNLP", "UXCOLREV"},
				tags:        []any{map[string]any{"tag": "/Reading"}, map[string]any{"tag": "#Domain/MT"}, map[string]any{"tag": "Glossary"}},
			},
			{
				key:         "UXITEM05",
				itemType:    "journalArticle",
				title:       "Scientometrics and Citation Networks in Digital Humanities",
				pub:         "Journal of Informetrics",
				date:        "2024",
				doi:         "10.1016/j.joi.2024.101482",
				abs:         "Analyzes cross-disciplinary knowledge diffusion pathways and scholarly community evolution through large-scale co-citation and co-word graphs.",
				extra:       "citation-key: liu2024hum\nrate: 3\nremark: Useful for related-work chapter",
				creators:    []any{map[string]any{"creatorType": "author", "lastName": "Liu", "firstName": "Siyuan"}},
				collections: []any{"UXCOLSOC"},
				tags:        []any{map[string]any{"tag": "/Unread"}, map[string]any{"tag": "#Method/Scientometrics"}},
			},
			{
				key:         "UXITEM06",
				itemType:    "journalArticle",
				title:       "Large Language Models as Zero-Shot Reasoners",
				pub:         "NeurIPS",
				date:        "2022",
				doi:         "10.5555/3600270.3601883",
				abs:         "We demonstrate that large language models are strong zero-shot reasoners by prompting step-by-step chains of thought without task-specific exemplars.",
				extra:       "citation-key: kojima2022cot\nrate: 4\nremark: Prompt ablation table on p. 6",
				creators:    []any{map[string]any{"creatorType": "author", "lastName": "Kojima", "firstName": "Takeshi"}},
				collections: []any{"UXCOLNLP"},
				tags:        []any{map[string]any{"tag": "/Read"}, map[string]any{"tag": "#Model/LLM"}},
			},
		}
	} else {
		items = []uxItemDef{
			{
				key:         "UXITEM01",
				itemType:    "journalArticle",
				title:       "Attention Is All You Need",
				pub:         "Nature Machine Intelligence",
				date:        "2023",
				doi:         "10.1038/s42256-023-00101-x",
				abs:         "The dominant sequence transduction models rely on recurrent or convolutional architectures. We propose the Transformer, built solely on self-attention mechanisms for long-range context modeling.",
				extra:       "citation-key: vaswani2023attention\nrate: 5\nremark: 必读基线模型，公式 (1)-(3) 重点核对",
				creators:    []any{map[string]any{"creatorType": "author", "lastName": "Vaswani", "firstName": "Ashish"}, map[string]any{"creatorType": "author", "lastName": "Shazeer", "firstName": "Noam"}},
				collections: []any{"UXCOLNLP", "UXCOLREV"},
				tags:        []any{map[string]any{"tag": "/精读"}, map[string]any{"tag": "#模型/Transformer"}, map[string]any{"tag": "方法/基线"}},
			},
			{
				key:         "UXITEM02",
				itemType:    "journalArticle",
				title:       "医学影像多尺度残差网络综述",
				pub:         "计算机学报",
				date:        "2024",
				doi:         "10.11897/SP.J.1016.2024.00128",
				abs:         "系统梳理面向 CT 与 MRI 医学影像的多尺度残差编码器结构、小样本分割泛化策略与临床辅助诊断落地实践。",
				extra:       "citation-key: zhang2024yixue\nrate: 5\nremark: 综述结构清晰，第 3.2 节实验对比可直接引用",
				creators:    []any{map[string]any{"creatorType": "author", "lastName": "张", "firstName": "明"}, map[string]any{"creatorType": "author", "lastName": "李", "firstName": "华"}},
				collections: []any{"UXCOLMED", "UXCOLREV"},
				tags:        []any{map[string]any{"tag": "/已读"}, map[string]any{"tag": "#领域/医学影像"}, map[string]any{"tag": "综述"}},
			},
			{
				key:         "UXITEM03",
				itemType:    "journalArticle",
				title:       "Retrieval-Augmented Generation for Knowledge-Intensive NLP",
				pub:         "IEEE Transactions on Pattern Analysis and Machine Intelligence",
				date:        "2022",
				doi:         "10.1109/TPAMI.2022.3496517",
				abs:         "We explore a general-purpose fine-tuning recipe for retrieval-augmented generation combining parametric memory and non-parametric dense retrieval.",
				extra:       "citation-key: lewis2022rag\nrate: 4\nremark: 外挂知识库检索架构参考",
				creators:    []any{map[string]any{"creatorType": "author", "lastName": "Lewis", "firstName": "Patrick"}},
				collections: []any{"UXCOLNLP"},
				tags:        []any{map[string]any{"tag": "/在读"}, map[string]any{"tag": "#模型/RAG"}, map[string]any{"tag": "方法/检索"}},
			},
			{
				key:         "UXITEM04",
				itemType:    "journalArticle",
				title:       "中文学术文献双语翻译与术语对齐方法研究",
				pub:         "中文信息学报",
				date:        "2025",
				doi:         "10.3969/j.issn.1003-0077.2025.02.001",
				abs:         "面向双语科研阅读场景，提出基于领域术语库约束与段落上下文缓存的实时划词翻译策略，显著提升专有名词一致性。",
				extra:       "citation-key: chen2025term\nrate: 4\nremark: 术语一致性约束思路值得借鉴",
				creators:    []any{map[string]any{"creatorType": "author", "lastName": "陈", "firstName": "雪"}, map[string]any{"creatorType": "author", "lastName": "王", "firstName": "强"}},
				collections: []any{"UXCOLNLP", "UXCOLREV"},
				tags:        []any{map[string]any{"tag": "/在读"}, map[string]any{"tag": "#领域/机器翻译"}, map[string]any{"tag": "术语库"}},
			},
			{
				key:         "UXITEM05",
				itemType:    "journalArticle",
				title:       "数字人文视角下的近代文献计量与知识网络重构",
				pub:         "中国社会科学",
				date:        "2024",
				doi:         "10.1000/cass.2024.08.003",
				abs:         "基于大规模学术引文网络与共词共引图谱，分析跨学科知识扩散路径与核心学者群落演化机制。",
				extra:       "citation-key: liu2024hum\nrate: 3\nremark: 可用于社会科学章节文献回顾",
				creators:    []any{map[string]any{"creatorType": "author", "lastName": "刘", "firstName": "思远"}},
				collections: []any{"UXCOLSOC"},
				tags:        []any{map[string]any{"tag": "/未读"}, map[string]any{"tag": "#方法/计量分析"}},
			},
			{
				key:         "UXITEM06",
				itemType:    "journalArticle",
				title:       "Large Language Models as Zero-Shot Reasoners",
				pub:         "NeurIPS",
				date:        "2022",
				doi:         "10.5555/3600270.3601883",
				abs:         "We demonstrate that large language models are strong zero-shot reasoners by prompting step-by-step chains of thought without task-specific exemplars.",
				extra:       "citation-key: kojima2022cot\nrate: 4\nremark: Prompt 消融实验表格见第 6 页",
				creators:    []any{map[string]any{"creatorType": "author", "lastName": "Kojima", "firstName": "Takeshi"}},
				collections: []any{"UXCOLNLP"},
				tags:        []any{map[string]any{"tag": "/已读"}, map[string]any{"tag": "#模型/LLM"}},
			},
		}
	}

	for _, it := range items {
		put(sync.TypeItem, it.key, map[string]any{
			"itemType":         it.itemType,
			"title":            it.title,
			"publicationTitle": it.pub,
			"date":             it.date,
			"DOI":              it.doi,
			"abstractNote":     it.abs,
			"extra":            it.extra,
			"creators":         it.creators,
			"collections":      it.collections,
			"tags":             it.tags,
			"dateAdded":        "2026-11-10 09:30:00",
			"dateModified":     "2026-12-01 16:45:00",
		})
	}

	ids := make(map[string]int64, len(items))
	for _, it := range items {
		ids[it.key] = savedItemID(t, a, it.key)
	}

	// Seed tag colors for status tags and hierarchical topic tags.
	var tagColors []store.TagColor
	if en {
		tagColors = []store.TagColor{
			{Name: "/Unread", Color: "#999999"},
			{Name: "/Reading", Color: "#FF8C19"},
			{Name: "/Read", Color: "#5FB236"},
			{Name: "/Deep Read", Color: "#576DD9"},
			{Name: "#Model/Transformer", Color: "#A28AE5"},
			{Name: "#Domain/Medical Imaging", Color: "#2EA8E5"},
		}
	} else {
		tagColors = []store.TagColor{
			{Name: "/未读", Color: "#999999"},
			{Name: "/在读", Color: "#FF8C19"},
			{Name: "/已读", Color: "#5FB236"},
			{Name: "/精读", Color: "#576DD9"},
			{Name: "#模型/Transformer", Color: "#A28AE5"},
			{Name: "#领域/医学影像", Color: "#2EA8E5"},
		}
	}
	if err := a.st.SetTagColors(tagColors); err != nil {
		t.Fatal(err)
	}

	// Seed relations and notes for Knowledge Graph & Notes Hub.
	_ = a.st.AddRelated(ids["UXITEM01"], ids["UXITEM03"])
	_ = a.st.AddRelated(ids["UXITEM01"], ids["UXITEM06"])
	_ = a.st.AddRelated(ids["UXITEM03"], ids["UXITEM04"])
	_ = a.st.AddRelated(ids["UXITEM02"], ids["UXITEM05"])

	if en {
		put(sync.TypeItem, "UXNOTE01", map[string]any{
			"itemType":   "note",
			"parentItem": "UXITEM01",
			"note":       `<div data-schema-version="9"><h1>Key Equations &amp; Reproduction Notes</h1><p>Scaled Dot-Product Attention divides by sqrt(d_k) to prevent vanishing gradients; compare with <a href="gotero://item/UXITEM03">RAG retrieval architecture</a> for extending context windows.</p></div>`,
		})
		put(sync.TypeItem, "UXNOTE02", map[string]any{
			"itemType":   "note",
			"parentItem": "UXITEM02",
			"note":       `<div data-schema-version="9"><h1>Medical Segmentation Ablations</h1><p>Multi-scale skip connections improve Dice by 3.4% on low-contrast CT lesion boundaries; adopt as Chapter 4 baseline.</p></div>`,
		})
	} else {
		put(sync.TypeItem, "UXNOTE01", map[string]any{
			"itemType":   "note",
			"parentItem": "UXITEM01",
			"note":       `<div data-schema-version="9"><h1>核心公式与实验复现要点</h1><p>Scaled Dot-Product Attention 除以 sqrt(d_k) 防止梯度消失；对比 <a href="gotero://item/UXITEM03">RAG 检索增强</a> 架构，可扩展上下文窗口。</p></div>`,
		})
		put(sync.TypeItem, "UXNOTE02", map[string]any{
			"itemType":   "note",
			"parentItem": "UXITEM02",
			"note":       `<div data-schema-version="9"><h1>医疗图像分割消融观察</h1><p>多尺度跳跃连接在低对比度 CT 病灶边界上提升 Dice 指标 3.4%，建议作为第 4 章基线。</p></div>`,
		})
	}

	// Seed PDF attachment + highlights + reading progress + reading heat.
	pdfBytes, err := os.ReadFile(filepath.Join("..", "reader", "testdata", "en.pdf"))
	if err != nil {
		t.Fatal(err)
	}
	attKey := "UXATT001"
	attDir := filepath.Join(a.dir, "storage", attKey)
	if err := os.MkdirAll(attDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(attDir, "Attention_Is_All_You_Need.pdf"), pdfBytes, 0o644); err != nil {
		t.Fatal(err)
	}
	put(sync.TypeItem, attKey, map[string]any{
		"itemType":    "attachment",
		"parentItem":  "UXITEM01",
		"linkMode":    "imported_file",
		"title":       "Attention Is All You Need.pdf",
		"contentType": "application/pdf",
		"filename":    "Attention_Is_All_You_Need.pdf",
	})
	attID := savedItemID(t, a, attKey)

	// Attach second PDF to UXITEM02 as well.
	zhPDF, err := os.ReadFile(filepath.Join("..", "reader", "testdata", "zh.pdf"))
	if err != nil {
		t.Fatal(err)
	}
	attKey2 := "UXATT002"
	attDir2 := filepath.Join(a.dir, "storage", attKey2)
	if err := os.MkdirAll(attDir2, 0o755); err != nil {
		t.Fatal(err)
	}
	att2File := "医学影像综述.pdf"
	att2Title := "医学影像多尺度残差网络综述.pdf"
	if en {
		att2File = "Medical_Imaging_Survey.pdf"
		att2Title = "Multi-Scale Residual Networks for Medical Imaging.pdf"
	}
	if err := os.WriteFile(filepath.Join(attDir2, att2File), zhPDF, 0o644); err != nil {
		t.Fatal(err)
	}
	put(sync.TypeItem, attKey2, map[string]any{
		"itemType":    "attachment",
		"parentItem":  "UXITEM02",
		"linkMode":    "imported_file",
		"title":       att2Title,
		"contentType": "application/pdf",
		"filename":    att2File,
	})
	attID2 := savedItemID(t, a, attKey2)

	// Highlights on UXATT001.
	addAnnotationItem(t, a, attKey, "Self-attention connects all positions with a constant number of sequentially executed operations.", "#ffd400", 1, "1")
	addAnnotationItem(t, a, attKey, "Multi-head attention allows the model to jointly attend to information from different representation subspaces.", "#2ea8e5", 1, "2")
	if en {
		addAnnotationItem(t, a, attKey2, "Multi-scale residual skip connections mitigate gradient degradation in deep encoders.", "#5fb236", 1, "3")
	} else {
		addAnnotationItem(t, a, attKey2, "多尺度残差结构有效缓解深层网络梯度退化问题。", "#5fb236", 1, "3")
	}

	// Seed Reading Progress and Reading Heat.
	a.st.SaveReadProgress(attKey, store.ReadKindPDF, 11, 15)
	a.st.SaveReadProgress(attKey2, store.ReadKindPDF, 14, 14)
	for p := 1; p <= 15; p++ {
		secs := 45
		if p == 4 || p == 5 {
			secs = 320
		} else if p >= 12 {
			secs = 15
		}
		_ = a.st.AddReadTime(store.ReadTimeWrite{Item: attID, Kind: store.ReadTimeKindPDF, Unit: p, Total: 15, Day: "2026-12-01", Secs: secs})
	}
	for p := 1; p <= 14; p++ {
		_ = a.st.AddReadTime(store.ReadTimeWrite{Item: attID2, Kind: store.ReadTimeKindPDF, Unit: p, Total: 14, Day: "2026-11-29", Secs: 90})
	}

	// Seed Journal Rank cache (no network calls).
	var rankRows []store.JournalRankRow
	if en {
		rankRows = []store.JournalRankRow{
			rankRow("Nature Machine Intelligence", `{"o":{"sciUp":"1区","sciUpTop":"Top","sci":"Q1","sciif":"18.8"}}`),
			rankRow("IEEE Transactions on Medical Imaging", `{"o":{"sciUp":"1区","sciUpTop":"Top","sci":"Q1","sciif":"10.6"}}`),
			rankRow("IEEE Transactions on Pattern Analysis and Machine Intelligence", `{"o":{"sciUp":"1区","sciUpTop":"Top","sci":"Q1","sciif":"20.8"}}`),
			rankRow("Computational Linguistics", `{"o":{"sciUp":"2区","sci":"Q1","sciif":"5.2"}}`),
			rankRow("Journal of Informetrics", `{"o":{"sciUp":"2区","sci":"Q1","sciif":"3.9"}}`),
			rankRow("NeurIPS", `{"o":{"ccf":"A","sci":"Q1"}}`),
		}
	} else {
		rankRows = []store.JournalRankRow{
			rankRow("Nature Machine Intelligence", `{"o":{"sciUp":"计算机科学1区","sciUpTop":"Top","sci":"Q1","sciif":"18.8"}}`),
			rankRow("计算机学报", `{"o":{"pku":"1","cssci":"CSSCI","eii":"EI","ami":"权威"}}`),
			rankRow("IEEE Transactions on Pattern Analysis and Machine Intelligence", `{"o":{"sciUp":"计算机科学1区","sciUpTop":"Top","sci":"Q1","sciif":"20.8"}}`),
			rankRow("中文信息学报", `{"o":{"pku":"1","cssci":"CSSCI","ami":"核心"}}`),
			rankRow("中国社会科学", `{"o":{"pku":"1","cssci":"CSSCI","ami":"顶级"}}`),
			rankRow("NeurIPS", `{"o":{"ccf":"A","sci":"Q1"}}`),
		}
	}
	a.jrank = jrank.NewService(&rankStubCache{rows: rankRows}, rankStubLookup{}, nil)
	t.Cleanup(a.jrank.Close)
	a.jrank.SetKey("demo-easyscholar-key-stored-locally")
	a.jrankSel = jrank.ParseSelection("")

	// Seed Cited Count cache (no network calls).
	now := time.Now()
	var citedRows []store.CitedCountRow
	if en {
		citedRows = []store.CitedCountRow{
			citedCacheRow("doi:10.1038/s42256-023-00101-x", 12845, now),
			citedCacheRow("doi:10.1109/tmi.2024.00128", 342, now),
			citedCacheRow("doi:10.1109/tpami.2022.3496517", 4890, now),
			citedCacheRow("doi:10.1162/coli_a_00512", 28, now),
			citedCacheRow("doi:10.1016/j.joi.2024.101482", 164, now),
			citedCacheRow("doi:10.5555/3600270.3601883", 3120, now),
		}
	} else {
		citedRows = []store.CitedCountRow{
			citedCacheRow("doi:10.1038/s42256-023-00101-x", 12845, now),
			citedCacheRow("doi:10.11897/sp.j.1016.2024.00128", 342, now),
			citedCacheRow("doi:10.1109/tpami.2022.3496517", 4890, now),
			citedCacheRow("doi:10.3969/j.issn.1003-0077.2025.02.001", 28, now),
			citedCacheRow("doi:10.1000/cass.2024.08.003", 164, now),
			citedCacheRow("doi:10.5555/3600270.3601883", 3120, now),
		}
	}
	a.cited = citations.NewService(&citedCache{rows: citedRows}, &citedStub{}, nil)
	t.Cleanup(a.cited.Close)

	// Enable Ethereal Style + Journal Rank + Cited + Progress columns.
	a.colOn = map[string]bool{
		"title":       true,
		"creators":    true,
		progressKind:  true,
		essStatusKind: true,
		essRatingKind: true,
		"journalRank": true,
		"citedCount":  true,
		"att":         true,
	}
	a.saveColumns()
	a.tblCols = a.visibleColumns()
	a.layout.collections = true
	a.layout.tags = true
	a.layout.item = true
	a.load()
	a.sig().sideW.Set(195)
	_ = a.st.SetPref(prefSplitPct, "72")
	splitPct = 72
	return a, ids, attID
}

func TestUXScreenshots(t *testing.T) {
	if os.Getenv("GOTERO_UX_SHOTS") == "" {
		t.Skip("set GOTERO_UX_SHOTS=1 to write screenshots")
	}
	outDir := uxShotsOutDir(t)
	en := uxShotIsEn()
	if en {
		prevLocale := i18n.Requested()
		i18n.SetLocale(i18n.EnUS)
		t.Cleanup(func() {
			i18n.SetLocale(prevLocale)
		})
	}

	// Restore global test hooks after run.
	autobibState.mu.Lock()
	oldAutobibTargets := append([]autobib.Target(nil), autobibState.targets...)
	oldAutobibStates := autobibState.states
	oldAutobibLoaded := autobibState.loaded
	autobibState.mu.Unlock()
	t.Cleanup(func() {
		autobibState.mu.Lock()
		autobibState.targets = oldAutobibTargets
		autobibState.states = oldAutobibStates
		autobibState.loaded = oldAutobibLoaded
		autobibState.loading = false
		autobibState.mu.Unlock()
	})

	// ------------------------------------------------------------------
	// 1. 主文库浅色 / 深色 / Ethereal Style 状态选择器
	// ------------------------------------------------------------------
	a, ids, attID := uxFixtureApp(t)
	mainTT := uxNewTester(t, a.rootView, 1400, 800)
	settle(mainTT, 4)
	if err := mainTT.Click("Attention Is All You Need"); err != nil {
		t.Fatal(err)
	}
	settle(mainTT, 3)
	uxWriteShot(t, mainTT, outDir, "01-library-light.png")

	mainTT.SetDark(true)
	secondTitle := "医学影像多尺度残差网络综述"
	if en {
		secondTitle = "Multi-Scale Residual Networks for Medical Imaging"
	}
	if err := mainTT.Click(secondTitle); err != nil {
		t.Fatal(err)
	}
	settle(mainTT, 3)
	uxWriteShot(t, mainTT, outDir, "02-library-dark.png")
	mainTT.SetDark(false)
	settle(mainTT, 2)

	statusLabel := "在读"
	if en {
		statusLabel = "Reading"
	}
	if err := mainTT.Click(statusLabel); err != nil {
		t.Fatal(err)
	}
	settle(mainTT, 2)
	uxWriteShot(t, mainTT, outDir, "03-library-status-picker.png")
	mainTT.Key(0, ui.KeyEscape)
	settle(mainTT, 2)

	// ------------------------------------------------------------------
	// 2. 挑论文：期刊分区设置页 & 被引次数设置页
	// ------------------------------------------------------------------
	a.set.jrank.input = "es_demo_secret_key_8f92a"
	a.set.jrank.loaded = true
	a.set.jrank.msg = tr("能用，试着查了 Nature，没问题")
	a.set.jrank.kind = jrankMsgOK
	a.set.pane = paneRank
	setTT := uxNewTester(t, a.settingsView, 920, 680)
	settle(setTT, 2)
	uxWriteShot(t, setTT, outDir, "04-jrank-settings.png")

	a.set.pane = paneCited
	settle(setTT, 2)
	uxWriteShot(t, setTT, outDir, "05-cited-settings.png")

	// ------------------------------------------------------------------
	// 3. 读和译：原生 PDF 阅读器（浅色 / 棕褐 / 深色扫描件+OCR条 / OCR弹窗 / 划词翻译）
	// ------------------------------------------------------------------
	a.openTab(attID)
	if !waitActivePage(mainTT, a, 20*time.Second) {
		t.Fatalf("reader first page did not render, status=%q", a.status)
	}
	r := a.activeReader()
	if r == nil {
		t.Fatal("activeReader nil")
	}
	r.sideOpen = true
	r.sig().sideOpen.Set(true)
	uxWaitReaderPage(t, r, mainTT, 0)
	uxWriteShot(t, mainTT, outDir, "06-reader-pdf-light.png")

	r.do(func() { r.chooseTheme("sepia", false) })()
	uxWaitReaderPage(t, r, mainTT, 0)
	uxWriteShot(t, mainTT, outDir, "07-reader-pdf-sepia.png")
	a.closeAllTabs()

	// Scanned PDF in dark theme + OCR prompt strip + OCR modal dialog.
	oldOCRAvail := ocrAvailableFn
	ocrAvailableFn = func() bool { return true }
	t.Cleanup(func() { ocrAvailableFn = oldOCRAvail })

	scanPath := ocrTempPDF(t, "scanned.pdf")
	scanTitle, scanAuthor := "经典力学导论（扫描影印版）", "朗道"
	if en {
		scanTitle, scanAuthor = "Classical Mechanics (Scanned Edition)", "Landau"
	}
	scanBook := addBook(t, a, scanTitle, scanAuthor, "1976")
	scanAtt := addRelativeAttachment(t, a, scanBook, "application/pdf", scanPath)
	scanKey, err := a.st.ItemKey(scanAtt)
	if err != nil {
		t.Fatal(err)
	}
	scanReader := ocrTestReader(t, a, scanAtt, scanKey, scanPath)
	scanReader.chooseTheme("dark", true)
	scanTT := uxNewTester(t, scanReader.view, 1200, 760)
	scanTT.SetDark(true)
	uxWaitReaderPage(t, scanReader, scanTT, 0)
	uxWriteShot(t, scanTT, outDir, "08-reader-pdf-dark-scan.png")
	scanTT.SetDark(false)

	a.openOCRDialog([]int64{scanAtt})
	a.ocrDlg.all = false
	a.ocrDlg.rangeText = "1"
	a.ocrDlg.allSig.Set(false)
	a.ocrDlg.rangeSig.Set("1")
	ocrTT := uxNewTester(t, func() {
		scanReader.view()
		a.ocrDialog()
	}, 960, 640)
	scanReader.do(func() { scanReader.chooseTheme("original", true) })()
	uxWaitReaderPage(t, scanReader, ocrTT, 0)
	settle(ocrTT, 3)
	uxWriteShot(t, ocrTT, outDir, "09-reader-ocr-dialog.png")
	a.ocrDlg.open = false
	a.ocrDlg.openSig.Set(false)
	a.closeAllTabs()

	// Translate popup card in PDF reader.
	trReader := trShotPDFReader(t)
	if en {
		trReader.opts.Pref = func(key, def string) string {
			if key == prefTrTo {
				return "en"
			}
			return def
		}
		trReader.opts.Translate = func(ctx context.Context, text string, next bool) (trResult, error) {
			time.Sleep(15 * time.Millisecond)
			return trResult{
				Text:     "Translation is a difficult art: one must listen to the rhythm of the original sentence and say it again without losing breath.",
				Detected: "es",
				Service:  "微软翻译",
			}, nil
		}
	}
	trTT := uxNewTester(t, trReader.view, 1200, 760)
	settle(trTT, 10)
	trShotSelectPDF(t, trTT, trReader)
	if err := trTT.Click(tr("翻译")); err != nil {
		t.Fatal(err)
	}
	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		trTT.Frame()
		if st, ok := trReader.tr.snap(); ok && !st.Loading && st.Dst != "" {
			trTT.Frame()
			break
		}
		time.Sleep(5 * time.Millisecond)
	}
	uxWriteShot(t, trTT, outDir, "10-reader-translate-card.png")

	// Translate settings, Termbase settings, Vocab list, Annot colors.
	if en {
		_ = a.st.SetPref(prefTrTo, "en")
		a.langtr.loaded = false
	}
	a.set.pane = paneTranslate
	setTT2 := uxNewTester(t, a.settingsView, 920, 720)
	settle(setTT2, 2)
	uxWriteShot(t, setTT2, outDir, "11-translate-settings.png")

	var terms []termbase.Term
	if en {
		terms = []termbase.Term{
			{Src: "self-attention", Dst: "Scaled Dot-Product Attention", Pair: "en→en", Note: "Core Transformer module"},
			{Src: "retrieval-augmented generation", Dst: "RAG", Pair: "en→en", Note: "Standard abbreviation"},
			{Src: "ablation study", Dst: "Ablation Experiment", Pair: "en→en", Note: "Evaluation section"},
			{Src: "fine-tuning", Dst: "Task Adaptation", Pair: "en→en"},
			{Src: "zero-shot reasoning", Dst: "Zero-Shot CoT", Pair: "en→en"},
		}
	} else {
		terms = []termbase.Term{
			{Src: "self-attention", Dst: "自注意力机制", Pair: "en→zh", Note: "Transformer 核心模块"},
			{Src: "retrieval-augmented generation", Dst: "检索增强生成", Pair: "en→zh", Note: "缩写 RAG"},
			{Src: "ablation study", Dst: "消融实验", Pair: "en→zh", Note: "实验章节固定译法"},
			{Src: "fine-tuning", Dst: "微调", Pair: "en→zh"},
			{Src: "zero-shot reasoning", Dst: "零样本推理", Pair: "en→zh"},
		}
	}
	for _, term := range terms {
		_, _ = a.st.AddTerm(term)
	}
	a.reloadTerms()
	a.set.pane = paneTerms
	settle(setTT2, 2)
	uxWriteShot(t, setTT2, outDir, "12-termbase-settings.png")

	vItem := a.vocabItemForAttachment("UXATT001", 1)
	now := time.Now()
	var vocabEntries []vocab.Entry
	if en {
		vocabEntries = []vocab.Entry{
			{Term: "transduction", Context: "The dominant sequence transduction models are based on complex recurrent networks.", Translation: "Sequence-to-sequence transformation", Item: vItem, AttachmentKey: "UXATT001", Pos: "page:1", PosLabel: "Page 1", Added: vocab.Stamp(now), Due: vocab.Today(now), Mastery: vocab.MasteryLearning, Step: 2},
			{Term: "subspace", Context: "Attend to information from different representation subspaces at different positions.", Translation: "Lower-dimensional linear subspace", Item: vItem, AttachmentKey: "UXATT001", Pos: "page:4", PosLabel: "Page 4", Added: vocab.Stamp(now.Add(-time.Hour)), Due: vocab.Today(now), Mastery: vocab.MasteryNew, Step: -1},
			{Term: "parallelizable", Context: "Recurrent models preclude parallelization within training examples.", Translation: "Capable of parallel computation", Item: vItem, AttachmentKey: "UXATT001", Pos: "page:2", PosLabel: "Page 2", Added: vocab.Stamp(now.Add(-2 * time.Hour)), Due: vocab.Today(now), Mastery: vocab.MasteryKnown, Step: 4},
			{Term: "autoregressive", Context: "Previously generated symbols as additional input when generating the next.", Translation: "Sequential token-by-token generation", Item: vItem, AttachmentKey: "UXATT001", Pos: "page:3", PosLabel: "Page 3", Added: vocab.Stamp(now.Add(-3 * time.Hour)), Due: vocab.Today(now), Mastery: vocab.MasteryLearning, Step: 1},
		}
	} else {
		vocabEntries = []vocab.Entry{
			{Term: "transduction", Context: "The dominant sequence transduction models are based on complex recurrent networks.", Translation: "转导；序列转换", Item: vItem, AttachmentKey: "UXATT001", Pos: "page:1", PosLabel: "第 1 页", Added: vocab.Stamp(now), Due: vocab.Today(now), Mastery: vocab.MasteryLearning, Step: 2},
			{Term: "subspace", Context: "Attend to information from different representation subspaces at different positions.", Translation: "子空间", Item: vItem, AttachmentKey: "UXATT001", Pos: "page:4", PosLabel: "第 4 页", Added: vocab.Stamp(now.Add(-time.Hour)), Due: vocab.Today(now), Mastery: vocab.MasteryNew, Step: -1},
			{Term: "parallelizable", Context: "Recurrent models preclude parallelization within training examples.", Translation: "可并行化的", Item: vItem, AttachmentKey: "UXATT001", Pos: "page:2", PosLabel: "第 2 页", Added: vocab.Stamp(now.Add(-2 * time.Hour)), Due: vocab.Today(now), Mastery: vocab.MasteryKnown, Step: 4},
			{Term: "autoregressive", Context: "Previously generated symbols as additional input when generating the next.", Translation: "自回归的", Item: vItem, AttachmentKey: "UXATT001", Pos: "page:3", PosLabel: "第 3 页", Added: vocab.Stamp(now.Add(-3 * time.Hour)), Due: vocab.Today(now), Mastery: vocab.MasteryLearning, Step: 1},
		}
	}
	for _, ve := range vocabEntries {
		_, _ = a.st.AddVocab(ve)
	}
	a.vocabReload()
	vocabTT := uxNewTester(t, a.vocabView, 1040, 680)
	settle(vocabTT, 2)
	uxWriteShot(t, vocabTT, outDir, "13-vocab-list.png")

	// 12-color annotation settings (seeded to 10 meaningful academic colors).
	palette := append([]reader.AnnotColor(nil), reader.DefaultAnnotColors...)
	if en {
		palette = append(palette,
			reader.AnnotColor{Value: "#00a6a6", Name: "Data & Experiments"},
			reader.AnnotColor{Value: "#7a5cff", Name: "Core Equations"},
		)
	} else {
		palette = append(palette,
			reader.AnnotColor{Value: "#00a6a6", Name: "数据与实验"},
			reader.AnnotColor{Value: "#7a5cff", Name: "核心公式"},
		)
	}
	_ = a.saveAnnotColors(palette)
	a.set.colors.load(palette)
	a.set.colors.usageOn = false
	annotTT := uxNewTester(t, func() {
		ui.Row().Style(s.Width(s.Fill), s.Height(s.Fill), s.Align(s.Stretch)).Children(func() {
			a.set.pane = paneReader
			a.settingsNav()
			ui.ScrollView().Style(s.Width(s.Fill), s.Height(s.Fill), s.Padding(20), s.Gap(12)).Children(func() {
				a.settingsAnnotColors()
			})
		})
	}, 920, 740)
	settle(annotTT, 2)
	uxWriteShot(t, annotTT, outDir, "14-annot-colors-settings.png")

	// ------------------------------------------------------------------
	// 4. 整理与写作：自动导出 .bib / 笔记与批注中心 / 关系图谱 / 快捷标签 / 命令面板 / 标识符添加
	// ------------------------------------------------------------------
	autobibState.mu.Lock()
	autobibState.loaded = true
	scope1 := "自然语言处理"
	if en {
		scope1 = "Natural Language Processing"
	}
	autobibState.targets = []autobib.Target{
		{ID: "ab-thesis", Path: "/Users/researcher/Documents/Thesis/chapters/refs.bib", Format: autobib.FormatBibTeX, ScopeName: scope1},
		{ID: "ab-all", Path: "/Users/researcher/Documents/Papers/gotero-library.bib", Format: autobib.FormatBibLaTeX, ScopeName: tr(libName)},
	}
	autobibState.states = map[string]autobibTargetState{
		"ab-thesis": {done: true, count: 186, at: time.Date(2026, 12, 3, 10, 42, 0, 0, time.Local)},
		"ab-all":    {done: true, count: 642, at: time.Date(2026, 12, 3, 11, 15, 0, 0, time.Local)},
	}
	autobibState.mu.Unlock()
	a.set.pane = paneExport
	settle(setTT, 2)
	uxWriteShot(t, setTT, outDir, "15-autobib-settings.png")

	a.hub.scope = hubScopeOptions[0]
	a.hub.kind = hubKindOptions[0]
	a.hub.since = hubSinceOptions[0]
	a.hubReload()
	hubTT := uxNewTester(t, a.notesHubView, 1020, 680)
	settle(hubTT, 3)
	uxWriteShot(t, hubTT, outDir, "16-notes-hub.png")

	a.openGraph(ids["UXITEM01"])
	settle(mainTT, 3)
	uxWriteShot(t, mainTT, outDir, "17-knowledge-graph.png")
	a.closeGraph()
	settle(mainTT, 2)

	// Quick tag picker dialog over main library.
	tagTT := uxNewTester(t, a.rootView, 1400, 800)
	settle(tagTT, 2)
	if err := tagTT.Click("Attention Is All You Need"); err != nil {
		t.Fatal(err)
	}
	settle(tagTT, 2)
	tagTT.Key(ui.Cmd|ui.Shift, ui.KeyB)
	settle(tagTT, 2)
	if en {
		tagTT.Type("Method")
	} else {
		tagTT.Type("方法")
	}
	settle(tagTT, 2)
	uxWriteShot(t, tagTT, outDir, "18-tags-quick.png")
	a.srch.tp.qt.sig().open.Set(false)
	a.srch.tp.qt = quickTagState{}
	settle(tagTT, 2)

	// Command palette overlay.
	a.sig().cmdQuery.Set("")
	a.cmdSel = 0
	a.inputFocused = false
	a.sv().cmdKey.Set("")
	cmdTT := uxNewTester(t, func() {
		a.rootView()
		ui.Overlay(func() {
			ui.Column().Key("ux-cmd-backdrop").Style(
				s.Position(s.Absolute), s.Left(0), s.Top(0),
				s.Width(1400), s.Height(800), s.Justify(s.Center), s.Align(s.Center),
				s.Background(s.RGBA(15, 23, 42, 0.28)),
			).Children(func() {
				ui.Column().Key("ux-cmd-card").Style(
					s.Width(560), s.Height(380), s.Radius(10),
					s.Shadow(s.BoxShadow{Y: 8, Blur: 24, Color: s.RGBA(0, 0, 0, 0.25)}),
				).Children(func() {
					a.cmdView()
				})
			})
		})
	}, 1400, 800)
	settle(cmdTT, 2)
	uxWriteShot(t, cmdTT, outDir, "19-command-palette.png")

	// Add by identifier (DOI / ISBN / arXiv) popover.
	lookTT := uxNewTester(t, a.rootView, 1400, 800)
	ls := a.look.sig()
	ls.open.Set(true)
	ls.text.Set("10.1038/s41586-024-07487-w\narXiv:2402.17764")
	ls.msgTitle.Set("")
	ls.msg.Set("")
	settle(lookTT, 2)
	if lookTT.HasText(tr("输入标签，或从下面挑一个")) {
		t.Fatal("quick tag picker still open in lookup screenshot")
	}
	uxWriteShot(t, lookTT, outDir, "20-lookup-identifier.png")
	ls.open.Set(false)
	ls.text.Set("")
	settle(mainTT, 1)

	// ------------------------------------------------------------------
	// 5. 无痛迁移与去官方依赖（核心亮点）
	// ------------------------------------------------------------------
	migApp := migrationApp(t)
	addBook(t, migApp, "现有工作文库示例", "张明", "2025")
	migApp.mig.sel = "/Users/researcher/Zotero"
	migApp.mig.probe = importer.Summary{Items: 1428, Attachments: 964, Notes: 312, Annotations: 2190, Collections: 38, StorageSize: 3860 * 1024 * 1024}
	migApp.mig.setProfileSummary(importer.ProfileSummary{
		ProfileDir: "/Users/researcher/Library/Application Support/Zotero/Profiles/default",
		MappedPrefs: []importer.RelayedPref{
			{SourceKey: "extensions.zotero.ZoteroPDFTranslate.secret", TargetKey: "langtr.key.deepl.key", Value: "hidden", Label: "DeepL 翻译密钥", Secret: true},
			{SourceKey: "extensions.zotero.greener.easyscholarKey", TargetKey: "jrank.easyscholarKey", Value: "hidden", Label: "期刊分区（easyScholar）密钥", Secret: true},
			{SourceKey: "extensions.zotero.attachmentRenameFormatString", TargetKey: "attachmentRenameTemplate", Value: "{{ authors }} - {{ year }} - {{ title }}", Label: "附件重命名模板"},
		},
		Extensions: []importer.ProfileExtension{
			{ID: "zotero-reading-list@test.example", Name: "Reading List", FilePath: "/tmp/rl.xpi", PrefCount: 3},
			{ID: "zotmoov@test.example", Name: "ZotMoov", FilePath: "/tmp/zm.xpi", PrefCount: 2},
			{ID: "better-bibtex@test.example", Name: "Better BibTeX for Zotero", FilePath: "/tmp/bbt.xpi", Builtin: true, BuiltinReason: "已内置"},
		},
	})
	migApp.mig.step = migStepPreview
	migApp.migBegin()
	migApp.dir = "/Users/researcher/Gotero"
	migApp.mig.totalItems = 1428
	migTT := uxNewTester(t, migApp.migrateView, 680, 560)
	settle(migTT, 2)
	uxWriteShot(t, migTT, outDir, "21-migrate-wizard.png")

	// Pure WebDAV full sync settings.
	_ = a.st.SetPref(prefWebDAVEnabled, "1")
	_ = a.st.SetPref(prefWebDAVURL, "https://dav.jianguoyun.com/dav/Gotero/")
	_ = a.st.SetPref(prefWebDAVUsername, "researcher@example.com")
	_ = a.st.SetPref(prefWebDAVPassword, "app-password-demo")
	_ = a.st.SetPref(prefWebDAVInitializedURL, "https://dav.jianguoyun.com/dav/Gotero/")
	_ = a.st.SetPref(prefWebDAVAuto, "1")
	_ = a.st.SetPref(prefWebDAVLastSyncAt, "2026-12-03 13:20:18")
	if en {
		_ = a.st.SetPref(prefWebDAVLastSummary, "Uploaded 18 · Downloaded 6 · Skipped 142 · 12 attachments")
	} else {
		_ = a.st.SetPref(prefWebDAVLastSummary, "上传 18 · 下载 6 · 跳过 142 · 附件 12 个（坚果云 WebDAV）")
	}
	a.set.pane = paneSync
	syncTT := uxNewTester(t, a.settingsView, 920, 740)
	settle(syncTT, 2)
	uxWriteShot(t, syncTT, outDir, "22-webdav-sync.png")

	// Browser capture extension ("Gotero 抓取") settings + 4-digit pairing dialog.
	client1Name, client2Name, pairName := "Gotero 抓取（实验室桌面）", "Gotero 抓取（笔记本）", "Gotero 抓取扩展"
	if en {
		client1Name, client2Name, pairName = "Gotero Capture (Lab Desktop)", "Gotero Capture (Laptop)", "Gotero Capture Extension"
	}
	pairedRaw, err := json.Marshal([]persistedCaptureClient{
		{
			TokenHash:  "hash-chrome-01",
			ClientID:   "ext-chrome-ux",
			ClientName: client1Name,
			Browser:    "Chrome",
			CreatedAt:  time.Now().Add(-72 * time.Hour),
			LastUsedAt: time.Now().Add(-8 * time.Minute),
		},
		{
			TokenHash:  "hash-firefox-02",
			ClientID:   "ext-firefox-ux",
			ClientName: client2Name,
			Browser:    "Firefox",
			CreatedAt:  time.Now().Add(-24 * time.Hour),
			LastUsedAt: time.Now().Add(-2 * time.Hour),
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	_ = a.st.SetPref(prefCapturePairedClients, string(pairedRaw))
	a.startCaptureServerWith(captureServerOptions{
		ephemeral: true,
		capturer:  webcapture.New(nil),
	})
	t.Cleanup(a.stopCaptureServer)

	a.set.pane = paneCapture
	settle(syncTT, 2)
	uxWriteShot(t, syncTT, outDir, "23-browser-capture-ext.png")

	capSt := a.captureState()
	capSt.mu.Lock()
	capSt.activePair = &connector.PairingChallenge{
		PairID:    "pair-ux-demo",
		Code:      "4829",
		Name:      pairName,
		Browser:   "Chrome",
		ExpiresAt: time.Now().Add(2*time.Minute + 45*time.Second),
	}
	capSt.mu.Unlock()
	pairTT := uxNewTester(t, a.capturePairDialogView, 480, 340)
	settle(pairTT, 2)
	uxWriteShot(t, pairTT, outDir, "24-capture-pair-dialog.png")

	// ------------------------------------------------------------------
	// 6. 社区插件与 AI：.xpi 插件管理 / 本机 MCP / 外观设置 / 关于与自动更新
	// ------------------------------------------------------------------
	xpiApp := xpiTestApp(t)
	rlCol, rlMenu, zopLabel, atMenu := "阅读清单", "加入阅读清单", "Zoplicate 查重", "批量执行动作"
	if en {
		rlCol, rlMenu, zopLabel, atMenu = "Reading List", "Add to Reading List", "Zoplicate", "Batch Actions"
	}
	xpiReadingList := writeAppXPI(t, "reading-list@example.com", "Reading List", fmt.Sprintf(`function startup() { Zotero.ItemTreeManager.registerColumn({ dataKey: "rl", label: %q }); Zotero.MenuManager.registerMenu({ menuID: "rl-menu", label: %q }); }`, rlCol, rlMenu))
	xpiZoplicate := writeAppXPI(t, "zoplicate@example.com", "Zoplicate", fmt.Sprintf(`function startup() { Zotero.PreferencePanes.register({ pluginID: "zoplicate@example.com", label: %q }); }`, zopLabel))
	xpiActions := writeAppXPI(t, "actions-tags@example.com", "Actions & Tags", fmt.Sprintf(`function startup() { Zotero.MenuManager.registerMenu({ menuID: "at-menu", label: %q }); Zotero.PreferencePanes.register({ pluginID: "actions-tags@example.com", label: "Actions & Tags" }); }`, atMenu))
	for _, p := range []string{xpiReadingList, xpiZoplicate, xpiActions} {
		if _, err := xpiApp.xpi.Install(context.Background(), p); err != nil {
			t.Fatal(err)
		}
	}
	xpiApp.set.plug = "xpi:reading-list@example.com"
	plugTT := uxNewTester(t, xpiApp.pluginsView, 820, 560)
	settle(plugTT, 2)
	uxWriteShot(t, plugTT, outDir, "25-xpi-plugins.png")

	_ = a.st.SetPref(prefMCPEnabled, "true")
	a.openPluginPage(builtinPluginKey("mcp"))
	mcpTT := uxNewTester(t, a.settingsView, 920, 640)
	settle(mcpTT, 2)
	uxWriteShot(t, mcpTT, outDir, "26-mcp-settings.png")
	a.set.plug = ""

	a.set.accent = "#2563eb"
	a.set.accentOwn = true
	a.set.pane = paneAppearance
	appTT := uxNewTester(t, a.settingsView, 920, 680)
	settle(appTT, 2)
	uxWriteShot(t, appTT, outDir, "27-appearance-settings.png")

	// About & Auto-Updater window showing available update state.
	updApp := testApp(t)
	releaseNotes := "• 优化扫描件深色反色清晰度与多栏批注渲染\n• 新增 WebDAV 增量同步状态摘要与冲突找回"
	if en {
		releaseNotes = "• Improved scanned PDF dark-mode inversion clarity & multi-column annotations\n• Added WebDAV incremental sync summary & conflict recovery"
	}
	updBackend := &mockUpdateBackend{
		enabled: true,
		checkFn: func(context.Context, bool) (*updateCandidate, error) {
			return &updateCandidate{
				Version: "0.1.1",
				Notes:   releaseNotes,
			}, nil
		},
	}
	updApp.setUpdaterBackend(updBackend)
	if err := updApp.updater().Check(context.Background()); err != nil {
		t.Fatal(err)
	}
	aboutTT := uxNewTester(t, updApp.aboutView, 520, 440)
	settle(aboutTT, 2)
	uxWriteShot(t, aboutTT, outDir, "28-about-updater.png")
	_ = fmt.Sprintf("generated 28 UX screenshots in %s", outDir)
}
