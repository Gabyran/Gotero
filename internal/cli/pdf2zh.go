package cli

import (
	"context"
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"

	"gotero/internal/aichat"
	"gotero/internal/i18n"
	"gotero/internal/langtr"
	"gotero/internal/ocr/modelmgr"
	"gotero/internal/pdf2zh"
	"gotero/internal/store"
)

// pdf2zhTranslatorHook allows tests to supply a deterministic offline translator.
var pdf2zhTranslatorHook pdf2zh.Translator

func init() {
	c := &command{
		Name:  "pdf2zh",
		Usage: "gotero pdf2zh <status|model|translate> [options]",
	}
	c.Run = func(e *env, args []string) int { return runPDF2ZH(e, c, args) }
	register(c)
}

func pdf2zhDataDir(e *env) string {
	if e == nil {
		return ""
	}
	if d := e.effectiveDataDir(); d != "" {
		return d
	}
	if e.DB != "" {
		return filepath.Dir(e.DB)
	}
	return ""
}

func runPDF2ZH(e *env, c *command, args []string) int {
	if len(args) == 0 {
		return pdf2zhUsage(e)
	}
	sub := args[0]
	rest := args[1:]
	switch sub {
	case "status":
		return runPDF2ZHStatus(e, rest)
	case "model":
		return runPDF2ZHModel(e, rest)
	case "translate":
		return runPDF2ZHTranslate(e, rest)
	default:
		if isFileTarget(sub) {
			return runPDF2ZHTranslate(e, args)
		}
		return pdf2zhUsage(e)
	}
}

func pdf2zhUsage(e *env) int {
	fmt.Fprintln(e.Stderr, "usage: gotero pdf2zh <status|model|translate> [options]")
	fmt.Fprintln(e.Stderr, "  gotero pdf2zh status [--json]")
	fmt.Fprintln(e.Stderr, "  gotero pdf2zh model <download|remove> [--mirror URL] [--json]")
	fmt.Fprintln(e.Stderr, "  gotero pdf2zh translate <pdf路径> [--out 目录] [--engine auto|go|babeldoc] [--mode dual|mono|both] [--dual-layout side-by-side|alternating] [--pages 1,3-5] [--from auto] [--to zh-CN] [--json]")
	return 2
}

func runPDF2ZHStatus(e *env, args []string) int {
	fs := flag.NewFlagSet("pdf2zh status", flag.ContinueOnError)
	fs.SetOutput(e.Stderr)
	asJSON := fs.Bool("json", e.JSON, "以 JSON 输出结果")
	if err := parseFlagsPermissive(fs, args); err != nil || fs.NArg() > 0 {
		return pdf2zhUsage(e)
	}
	mgr := pdf2zh.NewEnvManager(pdf2zhDataDir(e))
	st := mgr.Status()
	if *asJSON {
		return e.printJSON(st)
	}
	fmt.Fprintf(e.Stdout, "%s: %s\n", i18n.T("纯 Go 内置引擎"), i18n.T("已就绪（零依赖开箱即用）"))
	if st.LayoutModelReady {
		fmt.Fprintf(e.Stdout, "DocLayout-YOLO ONNX: %s (%s)\n", i18n.T("已下载"), st.LayoutModelPath)
	} else {
		fmt.Fprintf(e.Stdout, "DocLayout-YOLO ONNX: %s（%s）\n", i18n.T("未下载"), i18n.T("可运行 `gotero pdf2zh model download` 下载 71.8 MB 版面模型"))
	}
	if st.RuntimeReady {
		fmt.Fprintf(e.Stdout, "ONNX Runtime: %s (%s)\n", i18n.T("已就绪"), st.RuntimePath)
	} else {
		fmt.Fprintf(e.Stdout, "ONNX Runtime: %s\n", i18n.T("未配置（可在文字识别设置中指定运行库，未配置时自动降级纯 Go 规则引擎）"))
	}
	if st.BabelDOCReady {
		fmt.Fprintf(e.Stdout, "%s: %s (%s)\n", i18n.T("外部 BabelDOC"), i18n.T("已检测到"), st.BabelDOCPath)
	}
	fmt.Fprintf(e.Stdout, "%s: %s\n", i18n.T("模型目录"), st.ModelRoot)
	return 0
}

func runPDF2ZHModel(e *env, args []string) int {
	if len(args) == 0 {
		return pdf2zhUsage(e)
	}
	sub := args[0]
	rest := args[1:]
	mgr := pdf2zh.NewEnvManager(pdf2zhDataDir(e))
	switch sub {
	case "status":
		return runPDF2ZHStatus(e, rest)
	case "download":
		fs := flag.NewFlagSet("pdf2zh model download", flag.ContinueOnError)
		fs.SetOutput(e.Stderr)
		mirror := fs.String("mirror", "", "自定义镜像根 URL")
		asJSON := fs.Bool("json", e.JSON, "以 JSON 输出结果")
		if err := parseFlagsPermissive(fs, rest); err != nil || fs.NArg() > 0 {
			return pdf2zhUsage(e)
		}
		st, err := mgr.EnsureAllReady(e.Ctx, modelmgr.DownloadOptions{
			Mirror: *mirror,
		}, func(stage string, done, total int64) {
			if !*asJSON && total > 0 {
				label := "DocLayout-YOLO"
				if stage == "runtime" {
					label = "ONNX Runtime"
				}
				fmt.Fprintf(e.Stderr, "\r%s %.1f / %.1f MB", label, float64(done)/(1<<20), float64(total)/(1<<20))
			}
		})
		if !*asJSON {
			fmt.Fprintln(e.Stderr)
		}
		if err != nil {
			return e.failJSON(*asJSON, err)
		}
		if *asJSON {
			return e.printJSON(st)
		}
		fmt.Fprintf(e.Stdout, "DocLayout-YOLO ONNX + Runtime %s: %s\n", i18n.T("下载完成"), st.ModelRoot)
		return 0
	case "remove":
		fs := flag.NewFlagSet("pdf2zh model remove", flag.ContinueOnError)
		fs.SetOutput(e.Stderr)
		asJSON := fs.Bool("json", e.JSON, "以 JSON 输出结果")
		if err := parseFlagsPermissive(fs, rest); err != nil || fs.NArg() > 0 {
			return pdf2zhUsage(e)
		}
		if err := mgr.RemoveLayoutModel(); err != nil {
			return e.failJSON(*asJSON, err)
		}
		if *asJSON {
			return e.printJSON(map[string]any{"removed": true, "root": mgr.ModelRoot()})
		}
		fmt.Fprintf(e.Stdout, "%s: %s\n", i18n.T("已移除 DocLayout-YOLO 版面模型"), mgr.ModelRoot())
		return 0
	default:
		return pdf2zhUsage(e)
	}
}

func runPDF2ZHTranslate(e *env, args []string) int {
	fs := flag.NewFlagSet("pdf2zh translate", flag.ContinueOnError)
	fs.SetOutput(e.Stderr)
	outDir := fs.String("out", "", "输出目录（默认与原 PDF 同目录）")
	engine := fs.String("engine", "auto", "翻译引擎：auto | go | babeldoc")
	mode := fs.String("mode", "dual", "输出模式：dual | mono | both")
	dualLayout := fs.String("dual-layout", "side-by-side", "双语版式：side-by-side | alternating")
	translateFirst := fs.Bool("dual-translate-first", false, "双语模式下将译文页放左侧/前面")
	pages := fs.String("pages", "", "只翻译指定页，例如 1,3-5")
	from := fs.String("from", "auto", "原文语言")
	to := fs.String("to", "zh-CN", "目标语言")
	conc := fs.Int("concurrency", 8, "并发翻译数 / QPS")
	skipRefs := fs.Bool("skip-refs", true, "跳过参考文献（纯 Go 引擎）")
	tables := fs.Bool("translate-tables", false, "翻译表格文本")
	noCache := fs.Bool("no-cache", false, "忽略本地翻译与版面缓存")
	ocrMode := fs.String("ocr-mode", "", "外部 BabelDOC 扫描件处理：auto | on | off")
	asJSON := fs.Bool("json", e.JSON, "以 JSON 输出结果")
	if err := parseFlagsPermissive(fs, args); err != nil {
		return pdf2zhUsage(e)
	}
	if fs.NArg() != 1 {
		return pdf2zhUsage(e)
	}
	inputPath := fs.Arg(0)
	if !isFileTarget(inputPath) {
		return e.failJSON(*asJSON, fmt.Errorf("pdf2zh: file not found: %s", inputPath))
	}
	targetDir := *outDir
	if strings.TrimSpace(targetDir) == "" {
		targetDir = filepath.Dir(inputPath)
	}

	tr, chatFn, oaCfg, terms := resolveCLITranslator(e)
	res, err := pdf2zh.TranslatePDF(e.Ctx, pdf2zh.Options{
		InputPath:          inputPath,
		OutputDir:          targetDir,
		Engine:             pdf2zh.NormalizeEngine(*engine),
		Mode:               pdf2zh.NormalizeOutputMode(*mode),
		DualLayout:         pdf2zh.NormalizeDualLayout(*dualLayout),
		DualTranslateFirst: *translateFirst,
		Pages:              *pages,
		From:               *from,
		To:                 *to,
		Concurrency:        *conc,
		SkipReferences:     *skipRefs,
		TranslateTables:    *tables,
		IgnoreCache:        *noCache,
		OCRMode:            *ocrMode,
		DataDir:            pdf2zhDataDir(e),
		Terms:              terms,
		Translator:         tr,
		OpenAI:             oaCfg,
		Progress: func(p pdf2zh.Progress) {
			if !*asJSON && p.Total > 0 {
				fmt.Fprintf(e.Stderr, "[%s %d/%d] %s\n", p.Stage, p.Done, p.Total, p.Message)
			}
		},
	}, pdf2zh.BabelDOCOptions{
		Chat: chatFn,
	})
	if err != nil {
		return e.failJSON(*asJSON, err)
	}
	if *asJSON {
		return e.printJSON(res)
	}
	fmt.Fprintf(e.Stdout, "%s: %s (DocLayout-YOLO=%v)\n", i18n.T("引擎"), res.Engine, res.UsedDocLayout)
	if res.MonoPath != "" {
		fmt.Fprintf(e.Stdout, "%s: %s\n", i18n.T("纯译文 PDF"), res.MonoPath)
	}
	if res.DualPath != "" {
		fmt.Fprintf(e.Stdout, "%s: %s\n", i18n.T("双语对照 PDF"), res.DualPath)
	}
	return 0
}

// resolveCLITranslator reuses Gotero's configured AI provider / termbase from gotero.db
// if available, and seamlessly falls back to free zero-key Microsoft Edge translate.
func resolveCLITranslator(e *env) (pdf2zh.Translator, pdf2zh.ChatFunc, pdf2zh.OpenAIConfig, []pdf2zh.TermEntry) {
	if pdf2zhTranslatorHook != nil {
		return pdf2zhTranslatorHook, nil, pdf2zh.OpenAIConfig{}, nil
	}
	var terms []pdf2zh.TermEntry
	if dbPath := e.effectiveDB(); dbPath != "" {
		if _, err := os.Stat(dbPath); err == nil {
			if st, err := store.Open(dbPath); err == nil {
				defer st.Close()
				if list, err := st.Terms(); err == nil {
					for _, t := range list {
						terms = append(terms, pdf2zh.TermEntry{Src: t.Src, Dst: t.Dst})
					}
				}
				ps := aichat.ParseProviders(st.Pref(aichat.PrefProviders, ""))
				sel := st.Pref("pdf2zh.model", "")
				if sel == "" {
					sel = st.Pref("bilingual.model", "")
				}
				if sel == "" {
					sel = st.Pref(aichat.PrefDefault, "")
				}
				if p, model, ok := aichat.Resolve(ps, sel); ok {
					oa := pdf2zh.OpenAIConfig{
						BaseURL: p.BaseURL,
						APIKey:  p.Key,
						Model:   model,
						Direct:  p.Protocol == aichat.ProtocolChat,
					}
					chatFn := func(ctx context.Context, msgs []pdf2zh.ChatMessage) (string, error) {
						am := make([]aichat.Message, len(msgs))
						for i, m := range msgs {
							am[i] = aichat.Message{Role: m.Role, Content: m.Content}
						}
						return aichat.Stream(ctx, nil, p, model, am, func(string) {})
					}
					trFn := func(ctx context.Context, text, from, to string) (string, error) {
						sys := fmt.Sprintf("You are an academic paper translator. Translate the user's text into %s accurately, preserving any {v0}/{v1} placeholders verbatim. Output ONLY the translation.", to)
						return aichat.Stream(ctx, nil, p, model, []aichat.Message{
							{Role: "system", Content: sys},
							{Role: "user", Content: text},
						}, func(string) {})
					}
					return trFn, chatFn, oa, terms
				}
			}
		}
	}
	// Zero-key fallback with sticky failover: once Edge fails (e.g. retired auth endpoint),
	// route directly to Google with zero wasted round trips, calling Service directly so
	// batched requests run in parallel without single-sentence serialization.
	edgeSvc, _ := langtr.New(langtr.Options{Provider: langtr.Edge})
	googleSvc, _ := langtr.New(langtr.Options{Provider: langtr.Google})
	var edgeDown atomic.Bool
	trFn := func(ctx context.Context, text, from, to string) (string, error) {
		if !edgeDown.Load() {
			r, err := edgeSvc.Translate(ctx, langtr.Request{Text: text, From: from, To: to})
			if err == nil && strings.TrimSpace(r.Text) != "" {
				return r.Text, nil
			}
			edgeDown.Store(true)
		}
		r2, err2 := googleSvc.Translate(ctx, langtr.Request{Text: text, From: from, To: to})
		if err2 != nil {
			return "", err2
		}
		return r2.Text, nil
	}
	return trFn, nil, pdf2zh.OpenAIConfig{}, terms
}
