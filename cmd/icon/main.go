package main

import (
	"bytes"
	"fmt"
	"image/png"
	"os"
	"path/filepath"

	"gotero/internal/appicon"
)

func main() {
	out := "resources"
	if len(os.Args) > 1 {
		out = os.Args[1]
	}
	if err := os.MkdirAll(out, 0o755); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	var pngBuf bytes.Buffer
	if err := png.Encode(&pngBuf, appicon.Render(1024)); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	if err := os.WriteFile(filepath.Join(out, "icon.png"), pngBuf.Bytes(), 0o644); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	ico, err := appicon.ICO()
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	if err := os.WriteFile(filepath.Join(out, "icon.ico"), ico, 0o644); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	fmt.Printf("%s/icon.png %d bytes\n%s/icon.ico %d bytes\n", out, pngBuf.Len(), out, len(ico))
}
