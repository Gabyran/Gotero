package pdf2zh

import (
	"bufio"
	"context"
	"encoding/csv"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"sync"
)

// BabelDOCOptions carries optional BabelDOC-specific execution hooks (e.g. AI chat bridge).
type BabelDOCOptions struct {
	Chat         ChatFunc
	BinaryPath   string // optional override (mainly for testing)
	MirrorMode   string
	HFEndpoint   string
}

var (
	reProgressFrac = regexp.MustCompile(`(\d+)\s*/\s*(\d+)`)
	reProgressPct  = regexp.MustCompile(`(\d{1,3})%`)
)

// buildBabelDOCArgs constructs the exact BabelDOC v0.8.1 CLI argument vector.
// Secrets (API key) are passed via a 0600 TOML config file (--config) rather than
// CLI argv so process listings (`ps`) never expose credentials.
func buildBabelDOCArgs(opts Options, outDir, baseURL, configPath, model, glossaryPath string) []string {
	args := []string{
		"--files", opts.InputPath,
		"--output", outDir,
		"--lang-in", BabelDOCLang(opts.From),
		"--lang-out", BabelDOCLang(opts.To),
		"--openai",
		"--openai-base-url", baseURL,
		"--openai-model", model,
		"--no-watermark",
	}
	if configPath != "" {
		args = append(args, "--config", configPath)
	}
	if p := strings.TrimSpace(opts.Pages); p != "" {
		args = append(args, "--pages", p)
	}
	qps := opts.Concurrency
	if qps <= 0 {
		qps = 4
	}
	args = append(args, "--qps", strconv.Itoa(qps))

	mode := NormalizeOutputMode(string(opts.Mode))
	switch mode {
	case OutputMono:
		args = append(args, "--no-dual")
	case OutputDual:
		args = append(args, "--no-mono")
	}
	if NormalizeDualLayout(string(opts.DualLayout)) == DualAlternating {
		args = append(args, "--use-alternating-pages-dual")
	}
	if opts.DualTranslateFirst {
		args = append(args, "--dual-translate-first")
	}
	if opts.TranslateTables {
		args = append(args, "--translate-table-text")
	}
	if m := strings.TrimSpace(opts.OCRMode); m == "auto" || m == "on" || m == "off" {
		args = append(args, "--ocr-mode", m)
	}
	if glossaryPath != "" {
		args = append(args, "--glossary-files", glossaryPath)
	}
	return args
}

// runBabelDOCEngine executes official BabelDOC CLI, bridging non-OpenAI Gotero
// translators through an ephemeral loopback OpenAI server when needed.
func runBabelDOCEngine(ctx context.Context, opts Options, bopts BabelDOCOptions) (Result, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	envMgr := NewEnvManager(opts.DataDir)
	binPath := strings.TrimSpace(bopts.BinaryPath)
	if binPath == "" {
		binPath = envMgr.DetectBabelDOC()
	}
	if binPath == "" {
		return Result{}, errors.New("pdf2zh: 未在本机检测到外部 babeldoc 命令；请直接使用内置纯 Go 引擎（支持下载 DocLayout-YOLO ONNX 模型）或在设置里指定本机 babeldoc 路径")
	}

	// Decide direct OpenAI endpoint vs ephemeral loopback bridge.
	baseURL := strings.TrimSpace(opts.OpenAI.BaseURL)
	apiKey := strings.TrimSpace(opts.OpenAI.APIKey)
	model := strings.TrimSpace(opts.OpenAI.Model)

	var bridge *openAIBridge
	if !opts.OpenAI.Direct || baseURL == "" || model == "" {
		var err error
		bridge, err = startOpenAIBridge(bopts.Chat, opts.Translator, opts.From, opts.To)
		if err != nil {
			return Result{}, fmt.Errorf("pdf2zh: start translator bridge for BabelDOC: %w", err)
		}
		defer bridge.Close()
		baseURL = bridge.baseURL
		apiKey = bridge.token
		if model == "" {
			model = "gotero-bridge"
		}
	} else if apiKey == "" {
		// BabelDOC CLI validates that --openai-api-key is non-empty even for local Ollama.
		apiKey = "gotero-local"
	}

	// Prepare temporary output dir & optional glossary CSV.
	if err := os.MkdirAll(opts.OutputDir, 0o755); err != nil {
		return Result{}, fmt.Errorf("pdf2zh: create output dir: %w", err)
	}
	tmpOut, err := os.MkdirTemp(opts.OutputDir, ".babeldoc-out-*")
	if err != nil {
		return Result{}, fmt.Errorf("pdf2zh: create temp dir: %w", err)
	}
	defer os.RemoveAll(tmpOut)

	glossaryPath := ""
	if len(opts.Terms) > 0 {
		gp, gErr := writeGlossaryCSV(tmpOut, opts.Terms)
		if gErr == nil {
			glossaryPath = gp
		}
	}

	configPath := filepath.Join(tmpOut, "babeldoc.toml")
	tomlBody := fmt.Sprintf("[babeldoc]\nopenai-api-key = %q\n", apiKey)
	if err := os.WriteFile(configPath, []byte(tomlBody), 0o600); err != nil {
		return Result{}, fmt.Errorf("pdf2zh: write babeldoc config: %w", err)
	}

	args := buildBabelDOCArgs(opts, tmpOut, baseURL, configPath, model, glossaryPath)
	cmdEnv := append([]string(nil), os.Environ()...)
	cmdEnv = append(cmdEnv, "PYTHONUTF8=1", "NO_COLOR=1")
	if hf := strings.TrimSpace(bopts.HFEndpoint); hf != "" {
		cmdEnv = append(cmdEnv, "HF_ENDPOINT="+hf)
	}

	report := func(done, total int, msg string) {
		if opts.Progress != nil {
			opts.Progress(Progress{Stage: "babeldoc", Done: done, Total: total, Message: msg})
		}
	}
	report(0, 100, "启动 BabelDOC 引擎")

	var tailLines []string
	var tailMu sync.Mutex
	onLine := func(line string) {
		line = strings.TrimSpace(line)
		if line == "" {
			return
		}
		tailMu.Lock()
		if len(tailLines) >= 20 {
			tailLines = append(tailLines[1:], line)
		} else {
			tailLines = append(tailLines, line)
		}
		tailMu.Unlock()

		if done, total, ok := parseBabelDOCProgress(line); ok {
			report(done, total, truncateLine(line, 90))
		} else if strings.Contains(strings.ToLower(line), "translat") ||
			strings.Contains(strings.ToLower(line), "layout") ||
			strings.Contains(strings.ToLower(line), "typeset") ||
			strings.Contains(strings.ToLower(line), "parse") {
			report(0, 0, truncateLine(line, 90))
		}
	}

	if err := runStreamingCommand(ctx, binPath, args, cmdEnv, onLine); err != nil {
		tailMu.Lock()
		snippet := strings.Join(tailLines, "\n")
		tailMu.Unlock()
		if snippet != "" {
			return Result{}, fmt.Errorf("pdf2zh: BabelDOC failed: %w\n%s", err, snippet)
		}
		return Result{}, fmt.Errorf("pdf2zh: BabelDOC failed: %w", err)
	}

	// Collect generated mono/dual PDFs from tmpOut and move atomically to opts.OutputDir.
	monoSrc, dualSrc := findBabelDOCOutputs(tmpOut)
	baseName := strings.TrimSuffix(filepath.Base(opts.InputPath), filepath.Ext(opts.InputPath))
	langTag := BabelDOCLang(opts.To)
	if langTag == "" {
		langTag = "zh"
	}

	res := Result{Engine: EngineBabelDOC}
	if monoSrc != "" {
		dst := filepath.Join(opts.OutputDir, fmt.Sprintf("%s.%s.mono.pdf", baseName, langTag))
		if err := copyFileAtomic(monoSrc, dst); err != nil {
			return Result{}, err
		}
		res.MonoPath = dst
	}
	if dualSrc != "" {
		dst := filepath.Join(opts.OutputDir, fmt.Sprintf("%s.%s.dual.pdf", baseName, langTag))
		if err := copyFileAtomic(dualSrc, dst); err != nil {
			return Result{}, err
		}
		res.DualPath = dst
	}
	if res.MonoPath == "" && res.DualPath == "" {
		return Result{}, errors.New("pdf2zh: BabelDOC finished but produced no output PDF files")
	}
	report(100, 100, "BabelDOC 翻译完成")
	return res, nil
}

func parseBabelDOCProgress(line string) (done, total int, ok bool) {
	if m := reProgressFrac.FindStringSubmatch(line); len(m) == 3 {
		d, err1 := strconv.Atoi(m[1])
		t, err2 := strconv.Atoi(m[2])
		if err1 == nil && err2 == nil && t > 0 && d <= t {
			return d, t, true
		}
	}
	if m := reProgressPct.FindStringSubmatch(line); len(m) == 2 {
		p, err := strconv.Atoi(m[1])
		if err == nil && p >= 0 && p <= 100 {
			return p, 100, true
		}
	}
	return 0, 0, false
}

// findBabelDOCOutputs locates BabelDOC's generated mono and dual PDFs inside outDir.
// BabelDOC names outputs e.g. "<stem>.<lang>.mono.pdf", "<stem>.no_watermark.<lang>.dual.pdf", etc.
func findBabelDOCOutputs(outDir string) (monoPath, dualPath string) {
	entries, err := os.ReadDir(outDir)
	if err != nil {
		return "", ""
	}
	for _, e := range entries {
		if e.IsDir() {
			continue
		}
		name := e.Name()
		low := strings.ToLower(name)
		if !strings.HasSuffix(low, ".pdf") {
			continue
		}
		full := filepath.Join(outDir, name)
		switch {
		case strings.Contains(low, ".dual.") || strings.HasSuffix(low, "-dual.pdf") || strings.HasSuffix(low, "_dual.pdf"):
			if dualPath == "" || strings.Contains(low, "no_watermark") {
				dualPath = full
			}
		case strings.Contains(low, ".mono.") || strings.HasSuffix(low, "-mono.pdf") || strings.HasSuffix(low, "_mono.pdf"):
			if monoPath == "" || strings.Contains(low, "no_watermark") {
				monoPath = full
			}
		}
	}
	return monoPath, dualPath
}

func writeGlossaryCSV(dir string, terms []TermEntry) (string, error) {
	p := filepath.Join(dir, "gotero-glossary.csv")
	f, err := os.Create(p)
	if err != nil {
		return "", err
	}
	defer f.Close()
	w := csv.NewWriter(f)
	if err := w.Write([]string{"source", "target"}); err != nil {
		return "", err
	}
	for _, t := range terms {
		src := strings.TrimSpace(t.Src)
		dst := strings.TrimSpace(t.Dst)
		if src == "" || dst == "" {
			continue
		}
		if err := w.Write([]string{src, dst}); err != nil {
			return "", err
		}
	}
	w.Flush()
	return p, w.Error()
}

func copyFileAtomic(src, dst string) error {
	data, err := os.ReadFile(src)
	if err != nil {
		return err
	}
	return writeFileAtomic(dst, data)
}

func runStreamingCommand(ctx context.Context, name string, args []string, env []string, onLine func(string)) error {
	cmd := exec.CommandContext(ctx, name, args...)
	if len(env) > 0 {
		cmd.Env = env
	}
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		return err
	}
	stderr, err := cmd.StderrPipe()
	if err != nil {
		return err
	}
	if err := cmd.Start(); err != nil {
		return err
	}
	var wg sync.WaitGroup
	readPipe := func(r io.Reader) {
		defer wg.Done()
		sc := bufio.NewScanner(r)
		sc.Buffer(make([]byte, 64*1024), 1024*1024)
		sc.Split(scanLinesOrCR)
		for sc.Scan() {
			if onLine != nil {
				onLine(sc.Text())
			}
		}
	}
	wg.Add(2)
	go readPipe(stdout)
	go readPipe(stderr)
	wg.Wait()
	return cmd.Wait()
}

// scanLinesOrCR splits on both \n and \r so tqdm / rich progress updates stream smoothly.
func scanLinesOrCR(data []byte, atEOF bool) (advance int, token []byte, err error) {
	if atEOF && len(data) == 0 {
		return 0, nil, nil
	}
	for i, b := range data {
		if b == '\n' || b == '\r' {
			return i + 1, data[:i], nil
		}
	}
	if atEOF {
		return len(data), data, nil
	}
	return 0, nil, nil
}
