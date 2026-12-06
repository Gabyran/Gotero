package cli

import (
	"context"
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"gotero/internal/aichat"
	"gotero/internal/i18n"
	"gotero/internal/langtr"
	"gotero/internal/pdf2zh"
	"gotero/internal/store"
)

// pdf2zhTranslatorHook allows tests to supply a deterministic offline translator.
var pdf2zhTranslatorHook pdf2zh.Translator

func init() {
	c := &command{
		Name:  "pdf2zh",
		Usage: "gotero pdf2zh <status|install|uninstall|translate> [options]",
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
	case "install":
		return runPDF2ZHInstall(e, rest)
	case "uninstall":
		return runPDF2ZHUninstall(e, rest)
	case "translate":
		return runPDF2ZHTranslate(e, rest)
	default:
		// Shorthand: `gotero pdf2zh paper.pdf ...` maps directly to `translate`.
		if isFileTarget(sub) {
			return runPDF2ZHTranslate(e, args)
		}
		return pdf2zhUsage(e)
	}
}

func pdf2zhUsage(e *env) int {
	fmt.Fprintln(e.Stderr, "usage: gotero pdf2zh <status|install|uninstall|translate> [options]")
	fmt.Fprintln(e.Stderr, "  gotero pdf2zh status [--json]")
	fmt.Fprintln(e.Stderr, "  gotero pdf2zh install [--mirror china|official] [--pypi URL] [--hf URL] [--skip-warmup] [--json]")
	fmt.Fprintln(e.Stderr, "  gotero pdf2zh uninstall [--json]")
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
	if st.BabelDOCReady {
		src := i18n.T("系统 PATH")
		if st.BabelDOCManaged {
			src = i18n.T("Gotero 隔离托管")
		}
		fmt.Fprintf(e.Stdout, "BabelDOC: %s (%s: %s)\n", i18n.T("已就绪"), src, st.BabelDOCPath)
		if st.BabelDOCVersion != "" {
			fmt.Fprintf(e.Stdout, "BabelDOC %s: %s\n", i18n.T("版本"), st.BabelDOCVersion)
		}
	} else {
		fmt.Fprintf(e.Stdout, "BabelDOC: %s（%s）\n", i18n.T("未安装"), i18n.T("可运行 `gotero pdf2zh install` 一键安装"))
	}
	if st.UVPath != "" {
		fmt.Fprintf(e.Stdout, "uv: %s\n", st.UVPath)
	}
	fmt.Fprintf(e.Stdout, "%s: %s\n", i18n.T("数据目录"), st.Root)
	return 0
}

func runPDF2ZHInstall(e *env, args []string) int {
	fs := flag.NewFlagSet("pdf2zh install", flag.ContinueOnError)
	fs.SetOutput(e.Stderr)
	mirror := fs.String("mirror", "china", "镜像模式：china | official")
	pypi := fs.String("pypi", "", "自定义 PyPI 源地址")
	hf := fs.String("hf", "", "自定义 HuggingFace 镜像地址")
	skipWarmup := fs.Bool("skip-warmup", false, "跳过预热下载版面模型与字体")
	asJSON := fs.Bool("json", e.JSON, "以 JSON 输出结果")
	if err := parseFlagsPermissive(fs, args); err != nil || fs.NArg() > 0 {
		return pdf2zhUsage(e)
	}
	mgr := pdf2zh.NewEnvManager(pdf2zhDataDir(e))
	st, err := mgr.Install(e.Ctx, pdf2zh.InstallOptions{
		MirrorMode: *mirror,
		PyPIIndex:  *pypi,
		HFEndpoint: *hf,
		SkipWarmup: *skipWarmup,
		Progress: func(p pdf2zh.Progress) {
			if !*asJSON {
				fmt.Fprintf(e.Stderr, "[%d/%d] %s\n", p.Done, p.Total, p.Message)
			}
		},
	})
	if err != nil {
		return e.failJSON(*asJSON, err)
	}
	if *asJSON {
		return e.printJSON(st)
	}
	fmt.Fprintf(e.Stdout, "BabelDOC %s: %s\n", i18n.T("安装完成"), st.BabelDOCPath)
	return 0
}

func runPDF2ZHUninstall(e *env, args []string) int {
	fs := flag.NewFlagSet("pdf2zh uninstall", flag.ContinueOnError)
	fs.SetOutput(e.Stderr)
	asJSON := fs.Bool("json", e.JSON, "以 JSON 输出结果")
	if err := parseFlagsPermissive(fs, args); err != nil || fs.NArg() > 0 {
		return pdf2zhUsage(e)
	}
	mgr := pdf2zh.NewEnvManager(pdf2zhDataDir(e))
	if err := mgr.Uninstall(); err != nil {
		return e.failJSON(*asJSON, err)
	}
	if *asJSON {
		return e.printJSON(map[string]any{"removed": true, "root": mgr.Root()})
	}
	fmt.Fprintf(e.Stdout, "%s: %s\n", i18n.T("已清理 BabelDOC 隔离环境"), mgr.Root())
	return 0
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
	conc := fs.Int("concurrency", 4, "并发翻译数 / QPS")
	skipRefs := fs.Bool("skip-refs", true, "跳过参考文献（纯 Go 引擎）")
	tables := fs.Bool("translate-tables", false, "翻译表格文本（BabelDOC）")
	ocrMode := fs.String("ocr-mode", "", "BabelDOC 扫描件处理：auto | on | off")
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
	fmt.Fprintf(e.Stdout, "%s: %s\n", i18n.T("引擎"), res.Engine)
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
	// Out-of-the-box zero-key fallback: Microsoft Edge Translate.
	svc, _ := langtr.New(langtr.Options{Provider: langtr.Edge})
	eng := langtr.NewEngine(svc)
	trFn := func(ctx context.Context, text, from, to string) (string, error) {
		r, err := eng.Translate(ctx, langtr.Request{Text: text, From: from, To: to})
		if err != nil {
			return "", err
		}
		return r.Text, nil
	}
	return trFn, nil, pdf2zh.OpenAIConfig{}, terms
}
