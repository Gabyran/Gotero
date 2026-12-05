package modelmgr

import (
	"runtime"
	"strings"
)

type PackKind string

const (
	KindModel   PackKind = "model"
	KindRuntime PackKind = "runtime"
)

type FileSpec struct {
	Path   string   `json:"path"`
	Bytes  int64    `json:"bytes"`
	SHA256 string   `json:"sha256"`
	URLs   []string `json:"urls"`
}

type Pack struct {
	ID              string     `json:"id"`
	Version         string     `json:"version"`
	Kind            PackKind   `json:"kind"`
	Script          string     `json:"script,omitempty"`
	Languages       []string   `json:"languages,omitempty"`
	OS              string     `json:"os,omitempty"`
	Arch            string     `json:"arch,omitempty"`
	License         string     `json:"license"`
	RequiresRuntime string     `json:"requires_runtime,omitempty"`
	Description     string     `json:"description"`
	Files           []FileSpec `json:"files"`
}

const (
	PackPPOCRv5ServerCJK = "ppocrv5-server-cjk"
	PackPPOCRv5CJK       = "ppocrv5-mobile-cjk"
	PackPPOCRv5Latin     = "ppocrv5-mobile-latin"
)

// BuiltinPacks returns the compiled-in trusted manifest catalog.
// Per ADR-0007, hashes are baked into the signed Gotero binary so mirror servers
// cannot forge model weights or executable runtime libraries.
func BuiltinPacks() []Pack {
	return []Pack{
		{
			ID:              PackPPOCRv5ServerCJK,
			Version:         "3.10.0",
			Kind:            KindModel,
			Script:          "cjk",
			Languages:       []string{"zh-Hans", "zh-Hant", "en-US", "ja-JP", "ko-KR"},
			License:         "Apache-2.0",
			RequiresRuntime: "onnxruntime>=1.20",
			Description:     "PP-OCRv5 Server (高精度大模型，中英等 5 种语言，约 165 MB)",
			Files: []FileSpec{
				{
					Path:   "det.onnx",
					Bytes:  88118768,
					SHA256: "0f8846b1d4bba223a2a2f9d9b44022fbc22cc019051a602b41a7fda9667e4cad",
					URLs: []string{
						"https://www.modelscope.cn/models/RapidAI/RapidOCR/resolve/v3.10.0/onnx/PP-OCRv5/det/ch_PP-OCRv5_det_server.onnx",
					},
				},
				{
					Path:   "rec.onnx",
					Bytes:  84577022,
					SHA256: "e09385400eaaaef34ceff54aeb7c4f0f1fe014c27fa8b9905d4709b65746562a",
					URLs: []string{
						"https://www.modelscope.cn/models/RapidAI/RapidOCR/resolve/v3.10.0/onnx/PP-OCRv5/rec/ch_PP-OCRv5_rec_server.onnx",
					},
				},
			},
		},
		{
			ID:              PackPPOCRv5CJK,
			Version:         "3.10.0",
			Kind:            KindModel,
			Script:          "cjk",
			Languages:       []string{"zh-Hans", "zh-Hant", "en-US", "ja-JP", "ko-KR"},
			License:         "Apache-2.0",
			RequiresRuntime: "onnxruntime>=1.20",
			Description:     "PP-OCRv5 Mobile (轻量离线模型，中英等 5 种语言，约 20.5 MB)",
			Files: []FileSpec{
				{
					Path:   "det.onnx",
					Bytes:  4819576,
					SHA256: "4d97c44a20d30a81aad087d6a396b08f786c4635742afc391f6621f5c6ae78ae",
					URLs: []string{
						"https://www.modelscope.cn/models/RapidAI/RapidOCR/resolve/v3.10.0/onnx/PP-OCRv5/det/ch_PP-OCRv5_det_mobile.onnx",
					},
				},
				{
					Path:   "rec.onnx",
					Bytes:  16631306,
					SHA256: "5825fc7ebf84ae7a412be049820b4d86d77620f204a041697b0494669b1742c5",
					URLs: []string{
						"https://www.modelscope.cn/models/RapidAI/RapidOCR/resolve/v3.10.0/onnx/PP-OCRv5/rec/ch_PP-OCRv5_rec_mobile.onnx",
					},
				},
			},
		},
		{
			ID:              PackPPOCRv5Latin,
			Version:         "3.10.0",
			Kind:            KindModel,
			Script:          "latin",
			Languages:       []string{"en-US", "es-ES", "fr-FR", "de-DE", "pt-PT", "it-IT", "nl-NL", "pl-PL", "tr-TR", "sv-SE", "da-DK", "nb-NO", "fi-FI", "cs-CZ", "ro-RO", "hu-HU", "vi-VN"},
			License:         "Apache-2.0",
			RequiresRuntime: "onnxruntime>=1.20",
			Description:     "PP-OCRv5 Mobile Latin (英语/西班牙语/法语/德语等拉丁语系，含重音字母)",
			Files: []FileSpec{
				{
					Path:   "det.onnx",
					Bytes:  4819576,
					SHA256: "4d97c44a20d30a81aad087d6a396b08f786c4635742afc391f6621f5c6ae78ae",
					URLs: []string{
						"https://www.modelscope.cn/models/RapidAI/RapidOCR/resolve/v3.10.0/onnx/PP-OCRv5/det/ch_PP-OCRv5_det_mobile.onnx",
					},
				},
				{
					Path:   "rec.onnx",
					Bytes:  7904513,
					SHA256: "b20bd37c168a570f583afbc8cd7925603890efbcdc000a59e22c269d160b5f5a",
					URLs: []string{
						"https://www.modelscope.cn/models/RapidAI/RapidOCR/resolve/v3.10.0/onnx/PP-OCRv5/rec/latin_PP-OCRv5_rec_mobile.onnx",
					},
				},
			},
		},
	}
}

// RuntimeLibraryName returns the expected ONNX Runtime shared library filename
// for the given GOOS.
func RuntimeLibraryName(goos string) string {
	switch goos {
	case "darwin":
		return "libonnxruntime.dylib"
	case "windows":
		return "onnxruntime.dll"
	default:
		return "libonnxruntime.so"
	}
}

// CurrentRuntimeLibraryName returns the ONNX Runtime shared library name for
// the current platform.
func CurrentRuntimeLibraryName() string {
	return RuntimeLibraryName(runtime.GOOS)
}

var latinOnlyLangs = map[string]bool{
	"en": true, "es": true, "fr": true, "de": true, "pt": true, "it": true,
	"nl": true, "pl": true, "tr": true, "sv": true, "da": true, "nb": true,
	"no": true, "fi": true, "cs": true, "ro": true, "hu": true, "vi": true,
	"ca": true, "eu": true, "gl": true, "id": true, "ms": true, "sk": true,
	"sl": true, "hr": true, "et": true, "lv": true, "lt": true, "is": true,
}

// RouteModelPack selects the appropriate local model pack ID for the requested
// BCP-47 languages (ADR-0006 Section 4.3). Pure Latin-script requests route to
// the Latin pack so accented characters (e.g. Spanish ñ/á/¿) and English spaces
// are preserved cleanly; CJK, mixed, or auto requests route to the CJK pack.
func RouteModelPack(languages []string) string {
	if len(languages) == 0 {
		return PackPPOCRv5CJK
	}
	allLatin := true
	for _, raw := range languages {
		tag := strings.ToLower(strings.ReplaceAll(strings.TrimSpace(raw), "_", "-"))
		if tag == "" || tag == "auto" {
			return PackPPOCRv5CJK
		}
		primary, _, _ := strings.Cut(tag, "-")
		if !latinOnlyLangs[primary] {
			allLatin = false
			break
		}
	}
	if allLatin {
		return PackPPOCRv5Latin
	}
	return PackPPOCRv5CJK
}
