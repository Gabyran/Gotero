package main

import (
	"context"
	"flag"
	"fmt"
	"image"
	"image/png"
	"os"
	"path/filepath"
	"strings"
	"time"

	"gotero/internal/pdf"
)

func main() {
	page := flag.Int("page", 1, "page number, 1-based; 0 renders all pages")
	scale := flag.Float64("scale", 1, "render scale")
	rotate := flag.Int("rotate", 0, "extra rotation")
	out := flag.String("o", "", "output png file, or directory when rendering all pages")
	password := flag.String("password", "", "document password")
	noAnnots := flag.Bool("noannots", false, "skip annotation appearances")
	flag.Parse()
	if flag.NArg() != 1 {
		fmt.Fprintln(os.Stderr, "usage: pdfrender [flags] file.pdf")
		os.Exit(2)
	}
	doc, err := pdf.OpenFile(flag.Arg(0), pdf.Options{Password: *password})
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	defer doc.Close()
	pages := []int{*page - 1}
	if *page == 0 {
		pages = pages[:0]
		for i := 0; i < doc.NumPages(); i++ {
			pages = append(pages, i)
		}
	}
	base := strings.TrimSuffix(filepath.Base(flag.Arg(0)), filepath.Ext(flag.Arg(0)))
	for _, i := range pages {
		p, err := doc.Page(i)
		if err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}
		w, h := p.Size()
		if pdf.NormalizeRotate(*rotate)%180 == 90 {
			w, h = h, w
		}
		img := image.NewRGBA(image.Rect(0, 0, max(1, int(w**scale+0.5)), max(1, int(h**scale+0.5))))
		start := time.Now()
		err = p.Render(context.Background(), img, pdf.RenderOptions{Scale: *scale, Rotate: *rotate, NoAnnotations: *noAnnots})
		if err != nil {
			fmt.Fprintln(os.Stderr, "page", i+1, err)
		}
		el := time.Since(start)
		name := *out
		switch {
		case name == "":
			name = fmt.Sprintf("%s-%d.png", base, i+1)
		case *page == 0:
			os.MkdirAll(name, 0o755)
			name = filepath.Join(name, fmt.Sprintf("%s-%d.png", base, i+1))
		}
		f, err := os.Create(name)
		if err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}
		png.Encode(f, img)
		f.Close()
		fmt.Printf("%s page %d %dx%d %v\n", name, i+1, img.Rect.Dx(), img.Rect.Dy(), el.Round(time.Millisecond))
	}
}
