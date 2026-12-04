package cli

import (
	"flag"
	"fmt"
	"path/filepath"
	"strings"

	"gotero/internal/i18n"
	"gotero/internal/ocr"
	"gotero/internal/ocr/modelmgr"
)

func ocrModelDir(e *env) string {
	dataDir := ""
	if e != nil && e.DB != "" {
		dataDir = filepath.Dir(e.DB)
	}
	return modelmgr.DefaultRoot(dataDir)
}

func runOCRModel(e *env, c *command, args []string) int {
	if len(args) == 0 {
		return ocrModelUsage(e)
	}
	sub := args[0]
	rest := args[1:]
	mgr := modelmgr.New(ocrModelDir(e))

	switch sub {
	case "status":
		return runOCRModelStatus(e, mgr, rest)
	case "scan":
		return runOCRModelScan(e, mgr, rest)
	case "download":
		return runOCRModelDownload(e, mgr, rest)
	case "use":
		return runOCRModelUse(e, mgr, rest)
	case "remove":
		return runOCRModelRemove(e, mgr, rest)
	default:
		return ocrModelUsage(e)
	}
}

func ocrModelUsage(e *env) int {
	fmt.Fprintln(e.Stderr, "usage: gotero ocr model <status|scan|download|use|remove> [options]")
	return 2
}

type ocrModelStatusOutput struct {
	Root      string               `json:"root"`
	SystemOCR bool                 `json:"systemOCR"`
	ONNXReady bool                 `json:"onnxReady"`
	Config    modelmgr.Config      `json:"config"`
	Packs     []modelmgr.PackState `json:"packs"`
}

func runOCRModelStatus(e *env, mgr *modelmgr.Manager, args []string) int {
	fs := flag.NewFlagSet("ocr model status", flag.ContinueOnError)
	fs.SetOutput(e.Stderr)
	asJSON := fs.Bool("json", false, "以 JSON 输出结果")
	if err := fs.Parse(args); err != nil || fs.NArg() > 0 {
		return ocrModelUsage(e)
	}
	cfg, err := mgr.LoadConfig()
	if err != nil {
		return e.fail(err)
	}
	states := mgr.InspectAll()
	_, activeErr := mgr.ResolveActive(nil)
	onnxReady := activeErr == nil
	if *asJSON {
		return e.printJSON(ocrModelStatusOutput{
			Root:      mgr.Root(),
			SystemOCR: ocr.Available(),
			ONNXReady: onnxReady,
			Config:    cfg,
			Packs:     states,
		})
	}
	fmt.Fprintf(e.Stdout, "%s: %s\n", i18n.T("模型目录"), mgr.Root())
	fmt.Fprintf(e.Stdout, "%s: %s  (%s=%v, %s=%v)\n",
		i18n.T("当前引擎"), cfg.Engine,
		i18n.T("系统原生"), ocr.Available(),
		i18n.T("本地 ONNX"), onnxReady,
	)
	if cfg.Model != "" {
		fmt.Fprintf(e.Stdout, "%s: %s\n", i18n.T("默认模型"), cfg.Model)
	}
	if cfg.RuntimePath != "" {
		fmt.Fprintf(e.Stdout, "%s: %s\n", i18n.T("运行库"), cfg.RuntimePath)
	}
	for _, st := range states {
		ext := ""
		if st.External {
			ext = " [" + i18n.T("外部引用") + "]"
		}
		fmt.Fprintf(e.Stdout, "  %-22s %-14s v%-7s%s  %s\n",
			st.Pack.ID, string(st.Status), st.Pack.Version, ext, st.Pack.Description)
	}
	return 0
}

func runOCRModelScan(e *env, mgr *modelmgr.Manager, args []string) int {
	fs := flag.NewFlagSet("ocr model scan", flag.ContinueOnError)
	fs.SetOutput(e.Stderr)
	registerRef := fs.Bool("register", false, "将匹配到的本机模型登记为外部只读引用")
	asJSON := fs.Bool("json", false, "以 JSON 输出结果")
	if len(args) == 0 {
		return ocrModelUsage(e)
	}
	dir := args[0]
	if err := fs.Parse(args[1:]); err != nil || fs.NArg() > 0 {
		return ocrModelUsage(e)
	}
	matches, err := mgr.ScanDirectory(e.Ctx, dir)
	if err != nil {
		return e.fail(err)
	}
	if *registerRef {
		for _, m := range matches {
			if err := mgr.RegisterExternal(m); err != nil {
				return e.fail(err)
			}
		}
	}
	if *asJSON {
		return e.printJSON(map[string]any{
			"dir":        dir,
			"registered": *registerRef,
			"matches":    matches,
		})
	}
	if len(matches) == 0 {
		fmt.Fprintln(e.Stdout, i18n.T("未在该目录中检测到匹配 SHA-256 的已知 OCR 模型包"))
		return 0
	}
	for _, m := range matches {
		status := i18n.T("已检测到")
		if *registerRef {
			status = i18n.T("已登记外部引用")
		}
		fmt.Fprintf(e.Stdout, "%s: %s@%s (%d files)\n", status, m.Pack.ID, m.Pack.Version, len(m.Files))
	}
	return 0
}

func runOCRModelDownload(e *env, mgr *modelmgr.Manager, args []string) int {
	fs := flag.NewFlagSet("ocr model download", flag.ContinueOnError)
	fs.SetOutput(e.Stderr)
	mirror := fs.String("mirror", "", "可选镜像基地址")
	asJSON := fs.Bool("json", false, "以 JSON 输出结果")
	if len(args) == 0 {
		return ocrModelUsage(e)
	}
	packID := args[0]
	if err := fs.Parse(args[1:]); err != nil || fs.NArg() > 0 {
		return ocrModelUsage(e)
	}
	var lastPct int = -1
	st, err := mgr.Download(e.Ctx, packID, modelmgr.DownloadOptions{
		Mirror: *mirror,
		Progress: func(p modelmgr.Progress) {
			if p.Total <= 0 {
				return
			}
			pct := int(p.Downloaded * 100 / p.Total)
			if pct >= lastPct+10 || pct == 100 {
				lastPct = pct
				fmt.Fprintf(e.Stderr, "download %s (%d/%d) %s %d%%\n", p.PackID, p.FileIndex+1, p.FileCount, p.File, pct)
			}
		},
	})
	if err != nil {
		return e.fail(err)
	}
	if *asJSON {
		return e.printJSON(st)
	}
	fmt.Fprintf(e.Stdout, "%s: %s@%s -> %s\n", i18n.T("下载完成"), st.Pack.ID, st.Pack.Version, st.Dir)
	return 0
}

func runOCRModelUse(e *env, mgr *modelmgr.Manager, args []string) int {
	fs := flag.NewFlagSet("ocr model use", flag.ContinueOnError)
	fs.SetOutput(e.Stderr)
	runtimePath := fs.String("runtime", "", "可选 ONNX Runtime 动态库路径")
	runtimeSHA := fs.String("runtime-sha256", "", "可选运行库期望 SHA-256")
	asJSON := fs.Bool("json", false, "以 JSON 输出结果")
	if len(args) == 0 {
		return ocrModelUsage(e)
	}
	target := strings.TrimSpace(args[0])
	if err := fs.Parse(args[1:]); err != nil || fs.NArg() > 0 {
		return ocrModelUsage(e)
	}

	cfg, err := mgr.LoadConfig()
	if err != nil {
		return e.fail(err)
	}
	switch target {
	case ocr.EngineAuto, ocr.EngineSystem, ocr.EngineONNX:
		cfg.Engine = target
	default:
		if _, ok := mgr.PackByID(target); !ok {
			if _, customOK := cfg.CustomModels[target]; !customOK {
				return e.fail(fmt.Errorf("unknown engine or model pack %q", target))
			}
		}
		cfg.Engine = ocr.EngineONNX
		cfg.Model = target
	}
	if *runtimePath != "" {
		if *runtimeSHA != "" {
			ok, verr := modelmgr.VerifyExecutable(*runtimePath, *runtimeSHA)
			if verr != nil {
				return e.fail(verr)
			}
			if !ok {
				return e.fail(fmt.Errorf("runtime %s failed sha256 verification", *runtimePath))
			}
		}
		cfg.RuntimePath = *runtimePath
		cfg.RuntimeSHA256 = *runtimeSHA
	}
	if err := mgr.SaveConfig(cfg); err != nil {
		return e.fail(err)
	}
	if *asJSON {
		return e.printJSON(cfg)
	}
	fmt.Fprintf(e.Stdout, "engine=%s model=%s\n", cfg.Engine, cfg.Model)
	return 0
}

func runOCRModelRemove(e *env, mgr *modelmgr.Manager, args []string) int {
	fs := flag.NewFlagSet("ocr model remove", flag.ContinueOnError)
	fs.SetOutput(e.Stderr)
	asJSON := fs.Bool("json", false, "以 JSON 输出结果")
	if len(args) == 0 {
		return ocrModelUsage(e)
	}
	packID := args[0]
	if err := fs.Parse(args[1:]); err != nil || fs.NArg() > 0 {
		return ocrModelUsage(e)
	}
	if err := mgr.Remove(packID); err != nil {
		return e.fail(err)
	}
	if *asJSON {
		return e.printJSON(map[string]any{"removed": packID})
	}
	fmt.Fprintf(e.Stdout, "%s: %s\n", i18n.T("已移除"), packID)
	return 0
}
