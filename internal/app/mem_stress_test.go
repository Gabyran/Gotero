//go:build mygo_v0_pending

package app

import (
	"bytes"
	"compress/zlib"
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"image"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"runtime"
	"runtime/debug"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	"gotero/internal/connector"
	"gotero/internal/pdfapi"
	"gotero/internal/webcapture"
)

// buildHeavyPDF generates a valid multi-page PDF containing both dense text
// streams AND an embedded compressed RGB XObject image (e.g. a 320x200 chart)
// so pdf/cos, pdf/render.Cache (glyphs + images), and nreader RGBA tiles are
// genuinely stressed under realistic academic paper workloads.
func buildHeavyPDF(title, author string, numPages, imgW, imgH int) []byte {
	// Create a deterministic RGB image payload compressed with FlateDecode.
	rawRGB := make([]byte, imgW*imgH*3)
	for y := 0; y < imgH; y++ {
		for x := 0; x < imgW; x++ {
			off := (y*imgW + x) * 3
			rawRGB[off] = byte((x*3 + y) % 256)
			rawRGB[off+1] = byte((x + y*2) % 256)
			rawRGB[off+2] = byte((x ^ y) % 256)
		}
	}
	var zbuf bytes.Buffer
	zw := zlib.NewWriter(&zbuf)
	_, _ = zw.Write(rawRGB)
	_ = zw.Close()
	imgData := zbuf.Bytes()

	var buf bytes.Buffer
	buf.WriteString("%PDF-1.4\n")
	// 1: Catalog, 2: Pages, 3: Font, 4: Image XObject
	// Page i: pageObj = 5 + i*2, contentObj = 6 + i*2
	totalObjs := 4 + numPages*2
	offsets := make([]int, totalObjs+1)

	writeObjBytes := func(id int, body []byte) {
		offsets[id] = buf.Len()
		fmt.Fprintf(&buf, "%d 0 obj\n", id)
		buf.Write(body)
		buf.WriteString("\nendobj\n")
	}
	writeObj := func(id int, body string) {
		writeObjBytes(id, []byte(body))
	}

	writeObj(1, "<< /Type /Catalog /Pages 2 0 R >>")
	var kids []string
	for i := 0; i < numPages; i++ {
		kids = append(kids, fmt.Sprintf("%d 0 R", 5+i*2))
	}
	writeObj(2, fmt.Sprintf("<< /Type /Pages /Kids [%s] /Count %d >>", strings.Join(kids, " "), numPages))
	writeObj(3, "<< /Type /Font /Subtype /Type1 /BaseFont /Helvetica >>")

	var imgObj bytes.Buffer
	fmt.Fprintf(&imgObj, "<< /Type /XObject /Subtype /Image /Width %d /Height %d /ColorSpace /DeviceRGB /BitsPerComponent 8 /Filter /FlateDecode /Length %d >>\nstream\n",
		imgW, imgH, len(imgData))
	imgObj.Write(imgData)
	imgObj.WriteString("\nendstream")
	writeObjBytes(4, imgObj.Bytes())

	safeTitle := pdfEscapeString(title)
	if len(safeTitle) > 80 {
		safeTitle = safeTitle[:80]
	}
	safeAuthor := pdfEscapeString(author)

	for i := 0; i < numPages; i++ {
		pageID := 5 + i*2
		contentID := 6 + i*2
		writeObj(pageID, fmt.Sprintf(
			"<< /Type /Page /Parent 2 0 R /MediaBox [0 0 612 792] /Resources << /Font << /F1 3 0 R >> /XObject << /Im1 4 0 R >> >> /Contents %d 0 R >>",
			contentID))

		var stream bytes.Buffer
		// Draw embedded chart figure in upper half
		fmt.Fprintf(&stream, "q\n360 0 0 220 120 480 cm\n/Im1 Do\nQ\n")
		// Dense text lines below figure
		fmt.Fprintf(&stream, "BT\n/F1 14 Tf\n54 450 Td\n(%s) Tj\n", safeTitle)
		fmt.Fprintf(&stream, "/F1 10 Tf\n0 -18 Td\n(Authors: %s | Page %d of %d | Transformer Benchmark Memory Evaluation) Tj\n", safeAuthor, i+1, numPages)
		for line := 0; line < 22; line++ {
			fmt.Fprintf(&stream, "0 -16 Td\n(Paragraph %d.%d: Memory stress analysis of PDF COS streams, glyph masks, image caches, text layers, and RGBA tile pools.) Tj\n", i+1, line+1)
		}
		stream.WriteString("ET\n")
		writeObj(contentID, fmt.Sprintf("<< /Length %d >>\nstream\n%sendstream", stream.Len(), stream.String()))
	}

	xrefPos := buf.Len()
	fmt.Fprintf(&buf, "xref\n0 %d\n0000000000 65535 f \n", totalObjs+1)
	for id := 1; id <= totalObjs; id++ {
		fmt.Fprintf(&buf, "%010d 00000 n \n", offsets[id])
	}
	fmt.Fprintf(&buf, "trailer\n<< /Size %d /Root 1 0 R >>\nstartxref\n%d\n%%%%EOF\n", totalObjs+1, xrefPos)
	return buf.Bytes()
}

type memSnap struct {
	HeapAllocMB float64
	HeapInuseMB float64
	HeapObjs    uint64
	SysMB       float64
	RSSMB       int
	Goroutines  int
}

func takeMemSnap(gc bool) memSnap {
	if gc {
		runtime.GC()
		debug.FreeOSMemory()
	}
	var ms runtime.MemStats
	runtime.ReadMemStats(&ms)
	return memSnap{
		HeapAllocMB: mb(ms.HeapAlloc),
		HeapInuseMB: mb(ms.HeapInuse),
		HeapObjs:    ms.HeapObjects,
		SysMB:       mb(ms.Sys),
		RSSMB:       nowRSSMB(),
		Goroutines:  runtime.NumGoroutine(),
	}
}

func (s memSnap) String() string {
	return fmt.Sprintf("HeapAlloc=%.1fMB HeapInuse=%.1fMB Objs=%d Sys=%.1fMB RSS=%dMB Goroutines=%d",
		s.HeapAllocMB, s.HeapInuseMB, s.HeapObjs, s.SysMB, s.RSSMB, s.Goroutines)
}

func TestMemStress_100Papers(t *testing.T) {
	papers := generate100Papers()
	numSwitches := 50
	churnCycles := 5
	waitLimit := 15 * time.Second
	if testing.Short() {
		papers = papers[:20]
		numSwitches = 10
		churnCycles = 2
	}
	a, _ := freshApp(t)
	ctx := context.Background()

	// Use 10-page PDFs with embedded 320x200 RGB chart figures (~20-35KB compressed, ~192KB decoded RGB each).
	sampleHeavy := buildHeavyPDF("Sample Heavy Paper", "Smith", 10, 320, 200)
	t.Logf("Heavy 10-page PDF size: %d bytes (with 320x200 RGB image XObject)", len(sampleHeavy))

	baseSnap := takeMemSnap(true)
	t.Logf("[MEM BASELINE] %s", baseSnap)

	// ------------------------------------------------------------------
	// Phase 1: Browser Extension Save Burst (100 papers + 100 heavy PDFs)
	// ------------------------------------------------------------------
	selection := connector.NewStaticSelection(a.st)
	selection.Set("L1")
	srv, err := connector.NewCaptureServer(connector.CaptureConfig{
		Host:      "127.0.0.1",
		Ephemeral: true,
		Version:   "10.0.7",
		Store:     a.st,
		Prefs:     a.st,
		Selection: selection,
		Importer:  a,
		Capturer:  webcapture.New(nil),
	})
	if err != nil {
		t.Fatal(err)
	}
	ts := httptest.NewServer(srv)
	defer ts.Close()

	pairResp, err := http.Post(ts.URL+"/gotero/v1/pair/start", "application/json", strings.NewReader(`{"clientName":"MemStress","browser":"chrome"}`))
	if err != nil {
		t.Fatal(err)
	}
	var pairStart struct {
		PairID string `json:"pairID"`
	}
	_ = json.NewDecoder(pairResp.Body).Decode(&pairStart)
	pairResp.Body.Close()
	if _, err := srv.ApprovePairing(pairStart.PairID); err != nil {
		t.Fatal(err)
	}
	statusResp, err := http.Get(ts.URL + "/gotero/v1/pair/status?id=" + pairStart.PairID)
	if err != nil {
		t.Fatal(err)
	}
	var pairStatus connector.PairingStatusResult
	_ = json.NewDecoder(statusResp.Body).Decode(&pairStatus)
	statusResp.Body.Close()
	token := pairStatus.Token

	tPhase1 := time.Now()
	var wg sync.WaitGroup
	errCh := make(chan error, 100)
	sem := make(chan struct{}, 4)
	for _, p := range papers {
		p := p
		wg.Add(1)
		sem <- struct{}{}
		go func() {
			defer wg.Done()
			defer func() { <-sem }()
			author := "Author"
			if len(p.Authors) > 0 {
				author = p.Authors[0].LastName
				if author == "" {
					author = p.Authors[0].Name
				}
			}
			pdfBytes := buildHeavyPDF(p.Title, author, 10, 320, 200)
			pageURL, htmlDoc := buildPaperHTML(p)
			payload, _ := json.Marshal(map[string]any{
				"url":   pageURL,
				"html":  htmlDoc,
				"title": p.Title,
				"tags":  []string{"mem-stress"},
				"attachments": []map[string]any{{
					"title":       fmt.Sprintf("heavy_%03d.pdf", p.Index),
					"filename":    fmt.Sprintf("heavy_%03d.pdf", p.Index),
					"contentType": "application/pdf",
					"dataBase64":  base64.StdEncoding.EncodeToString(pdfBytes),
				}},
			})
			req, _ := http.NewRequest(http.MethodPost, ts.URL+"/gotero/v1/capture", bytes.NewReader(payload))
			req.Header.Set("Content-Type", "application/json")
			req.Header.Set("Authorization", "Bearer "+token)
			resp, err := http.DefaultClient.Do(req)
			if err != nil {
				errCh <- err
				return
			}
			_, _ = io.Copy(io.Discard, resp.Body)
			resp.Body.Close()
			if resp.StatusCode != 201 {
				errCh <- fmt.Errorf("paper %d status=%d", p.Index, resp.StatusCode)
			}
		}()
	}
	wg.Wait()
	close(errCh)
	for err := range errCh {
		t.Fatal(err)
	}
	p1Peak := takeMemSnap(false)
	p1PostGC := takeMemSnap(true)
	t.Logf("[PHASE 1: Capture 100 heavy PDFs] took=%s\n  peak:    %s\n  post-GC: %s",
		time.Since(tPhase1).Round(time.Millisecond), p1Peak, p1PostGC)

	// Collect all 100 attachment IDs & keys
	rows, err := a.st.Query(`SELECT a.item AS id, i.key AS key FROM attachments a JOIN items i ON i.id=a.item WHERE i.deleted=0 ORDER BY a.item`)
	if err != nil {
		t.Fatal(err)
	}
	attIDs := make([]int64, 0, 100)
	attKeys := make([]string, 0, 100)
	for rows.Next() {
		attIDs = append(attIDs, rows.Int("id"))
		attKeys = append(attKeys, rows.Str("key"))
	}
	if len(attIDs) != len(papers) {
		t.Fatalf("expected %d attachments, got %d", len(papers), len(attIDs))
	}

	// ------------------------------------------------------------------
	// Phase 2: 100 Simultaneous Tabs + Heavy Switches + Zoom + Search
	// ------------------------------------------------------------------
	tt := ui.NewTester(a.rootView, 1440, 900)
	tt.Frame()
	a.openTabs(attIDs)
	if !waitActivePage(tt, a, waitLimit) {
		t.Fatal("initial batch tab failed to render")
	}

	var sw10, sw30, sw50 memSnap
	var peakHeapMB float64
	var peakRSSMB int
	tPhase2 := time.Now()
	for i := 0; i < numSwitches; i++ {
		target := a.tabs().list[(i*7)%len(a.tabs().list)]
		a.selectTab(target)
		if !waitActivePage(tt, a, waitLimit) {
			t.Fatalf("switch #%d tab %s failed to render", i+1, target.key)
		}
		if r := a.activeReader(); r != nil {
			// Exercise zooming, scrolling, and text extraction/search
			r.zoomBy(1.5, 400, 300)
			tt.Frame()
			_, _ = r.tl.Page(ctx, 0)
			_, _ = r.tl.Page(ctx, 1)
			r.query = "Memory"
			r.runSearch()
			tt.Frame()
		}
		snap := takeMemSnap(false)
		if snap.HeapAllocMB > peakHeapMB {
			peakHeapMB = snap.HeapAllocMB
		}
		if snap.RSSMB > peakRSSMB {
			peakRSSMB = snap.RSSMB
		}
		switch i + 1 {
		case 10:
			sw10 = takeMemSnap(true)
			t.Logf("[PHASE 2 @switch 10/%d post-GC] %s | pool=%+v", numSwitches, sw10, a.tabs().pool.Stats())
		case 30:
			sw30 = takeMemSnap(true)
			t.Logf("[PHASE 2 @switch 30/%d post-GC] %s | pool=%+v", numSwitches, sw30, a.tabs().pool.Stats())
		case numSwitches:
			sw50 = takeMemSnap(true)
			t.Logf("[PHASE 2 @switch %d/%d post-GC] %s | pool=%+v", numSwitches, numSwitches, sw50, a.tabs().pool.Stats())
		}
	}
	t.Logf("[PHASE 2 SUMMARY: %d tabs + %d heavy switches+zoom+search] took=%s peakHeap=%.1fMB peakRSS=%dMB",
		len(attIDs), numSwitches, time.Since(tPhase2).Round(time.Millisecond), peakHeapMB, peakRSSMB)

	// Check memory slope between switch 10 and final switch (should NOT leak linearly)
	if numSwitches > 10 {
		slopeMB := sw50.HeapAllocMB - sw10.HeapAllocMB
		t.Logf("[PHASE 2 LEAK CHECK] HeapAlloc delta (sw10 -> sw%d) = %+.1fMB (sw10=%.1fMB, sw%d=%.1fMB)",
			numSwitches, slopeMB, sw10.HeapAllocMB, numSwitches, sw50.HeapAllocMB)
		if slopeMB > 30.0 {
			t.Errorf("memory grew by %.1fMB across %d tab switches (possible leak)", slopeMB, numSwitches-10)
		}
	}

	// Close all tabs and check release
	a.closeAllTabs()
	tt.Frame()
	afterCloseAll := takeMemSnap(true)
	t.Logf("[AFTER closeAllTabs(%d)] %s | pool=%+v", len(attIDs), afterCloseAll, a.tabs().pool.Stats())

	// ------------------------------------------------------------------
	// Phase 3: Repeated Open / Render / Individual closeTab Churn
	// ------------------------------------------------------------------
	var cycle1, cycleLast memSnap
	batchSize := min(20, len(attIDs))
	tPhase3 := time.Now()
	for cycle := 1; cycle <= churnCycles; cycle++ {
		start := ((cycle - 1) * batchSize) % len(attIDs)
		batch := make([]int64, 0, batchSize)
		for j := 0; j < batchSize; j++ {
			batch = append(batch, attIDs[(start+j)%len(attIDs)])
		}
		a.openTabs(batch)
		// Render up to 5 tabs in this batch
		renderCount := min(5, len(a.tabs().list))
		step := max(1, len(a.tabs().list)/renderCount)
		for j := 0; j < renderCount; j++ {
			a.selectTab(a.tabs().list[(j*step)%len(a.tabs().list)])
			if !waitActivePage(tt, a, waitLimit) {
				t.Fatalf("cycle %d tab %d failed to render", cycle, j)
			}
		}
		// Close every tab individually via closeTab (tests active closeTab release!)
		for len(a.tabs().list) > 0 {
			a.closeTab(a.tabs().list[len(a.tabs().list)-1])
		}
		tt.Frame()
		snap := takeMemSnap(true)
		ps := a.tabs().pool.Stats()
		t.Logf("[PHASE 3 cycle %d/%d after closing %d tabs] %s | poolLive=%d poolIdle=%d poolBytes=%.1fMB",
			cycle, churnCycles, batchSize, snap, ps.Live, ps.Idle, mb(uint64(ps.Bytes)))
		if cycle == 1 {
			cycle1 = snap
		}
		if cycle == churnCycles {
			cycleLast = snap
		}
	}
	cycle5 := cycleLast
	t.Logf("[PHASE 3 SUMMARY: %dx%d churn] took=%s | HeapDelta(c1->c%d)=%+.1fMB | GoroutineDelta(c1->c%d)=%+d",
		churnCycles, batchSize, time.Since(tPhase3).Round(time.Millisecond), churnCycles, cycle5.HeapAllocMB-cycle1.HeapAllocMB, churnCycles, cycle5.Goroutines-cycle1.Goroutines)
	if os.Getenv("GOTERO_HEAP_PROF") != "" {
		writeHeapProfile(t, os.Getenv("GOTERO_HEAP_PROF"))
	}
	if ps := a.tabs().pool.Stats(); ps.Live != 0 || ps.Idle != 0 || ps.Bytes != 0 {
		t.Errorf("shared pool not cleanly drained after closing all tabs: %+v", ps)
	}
	if delta := afterCloseAll.HeapAllocMB - baseSnap.HeapAllocMB; delta > 15.0 {
		t.Errorf("HeapAlloc delta after closeAllTabs(100) = +%.1fMB (base=%.1fMB, after=%.1fMB), want <= +15MB (possible RGBA/bitmap leak)",
			delta, baseSnap.HeapAllocMB, afterCloseAll.HeapAllocMB)
	}
	if delta := cycle5.HeapAllocMB - baseSnap.HeapAllocMB; delta > 15.0 {
		t.Errorf("HeapAlloc delta after 5x20 churn = +%.1fMB (base=%.1fMB, after=%.1fMB), want <= +15MB (possible RGBA/bitmap leak)",
			delta, baseSnap.HeapAllocMB, cycle5.HeapAllocMB)
	}
	if cycle5.HeapAllocMB-cycle1.HeapAllocMB > 15.0 {
		t.Errorf("heap grew %.1fMB across 5 open/close churn cycles (possible leak)", cycle5.HeapAllocMB-cycle1.HeapAllocMB)
	}
	if cycle5.Goroutines-cycle1.Goroutines > 5 {
		t.Errorf("goroutines grew by %d across 5 open/close churn cycles (c1=%d, c5=%d)",
			cycle5.Goroutines-cycle1.Goroutines, cycle1.Goroutines, cycle5.Goroutines)
	}

	// ------------------------------------------------------------------
	// Phase 4: Concurrent Heavy Render of 100 PDFs (8 workers, 2x scale)
	// ------------------------------------------------------------------
	tPhase4 := time.Now()
	var concWG sync.WaitGroup
	concSem := make(chan struct{}, 8)
	concErrs := make(chan error, 100)
	for i, key := range attKeys {
		i, key := i, key
		concWG.Add(1)
		concSem <- struct{}{}
		go func() {
			defer concWG.Done()
			defer func() { <-concSem }()
			doc, dispose, err := a.openNativeDocument(key)
			if err != nil {
				concErrs <- fmt.Errorf("doc %d open: %w", i, err)
				return
			}
			defer func() {
				_ = doc.Close()
				if dispose != nil {
					dispose()
				}
			}()
			// Render page 0 & page 1 at 1.5x scale (image XObject + dense text)
			for pg := 0; pg < 2; pg++ {
				sz, err := doc.Size(pg)
				if err != nil {
					concErrs <- err
					return
				}
				w, h := int(sz.W*1.5), int(sz.H*1.5)
				dst := image.NewRGBA(image.Rect(0, 0, w, h))
				if err := doc.Render(ctx, pdfapi.RenderRequest{Page: pg, Scale: 1.5}, dst); err != nil {
					concErrs <- fmt.Errorf("doc %d page %d render: %w", i, pg, err)
					return
				}
			}
		}()
	}
	concWG.Wait()
	close(concErrs)
	for err := range concErrs {
		t.Fatal(err)
	}
	p4Peak := takeMemSnap(false)
	p4PostGC := takeMemSnap(true)
	t.Logf("[PHASE 4: Concurrent 8-worker render 100x2 heavy pages @1.5x] took=%s\n  peak:    %s\n  post-GC: %s",
		time.Since(tPhase4).Round(time.Millisecond), p4Peak, p4PostGC)

	if os.Getenv("GOTERO_MEM_FOOTPRINT") == "1" {
		t.Logf("macOS footprint:\n%s", footprintSummary(t))
	}
}
