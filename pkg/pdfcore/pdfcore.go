// Package pdfcore provides a library-level Go API for PDF generation and processing.
//
// PDFCore unifies three concerns behind a small surface:
//   - PDF generation from Handlebars templates, raw HTML, or a streaming layout builder.
//   - 10+ built-in business templates (invoice, contract, resume, report, certificate,
//     business card, meeting minutes, receipt, quotation, delivery order).
//   - PDF post-processing: merge, split, compress, watermark, encrypt/decrypt,
//     OCR (via tesseract), metadata extraction and signing placeholders.
//
// Quick start:
//
//	core := pdfcore.New(pdfcore.DefaultOptions())
//	pdf, err := core.GenerateFromTemplate(ctx, "invoice", invoiceData)
//	// or  core.GenerateFromHTML(ctx, "<h1>Hello</h1>")
//	// or  b := core.NewStream(); b.AddText("Hi"); pdf := b.Output()
//	merged, _ := core.Merge(pdfA, pdfB)
//
// The library shares 100% of the implementation with the HTTP API and the CLI,
// so behaviour is identical across all three entry points.
package pdfcore

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io/ioutil"
	"os"
	"path/filepath"
	"strings"
	"time"

	apperr "github.com/pdfmaster/pdfcore/internal/errors"
	"github.com/pdfmaster/pdfcore/internal/batch"
	"github.com/pdfmaster/pdfcore/internal/config"
	"github.com/pdfmaster/pdfcore/internal/elements"
	"github.com/pdfmaster/pdfcore/internal/fonts"
	"github.com/pdfmaster/pdfcore/internal/generators"
	"github.com/pdfmaster/pdfcore/internal/html2pdf"
	"github.com/pdfmaster/pdfcore/internal/layout"
	"github.com/pdfmaster/pdfcore/internal/pdfops"
	tpl "github.com/pdfmaster/pdfcore/internal/template"
)

// Options controls how PDFCore initialises its sub-systems.
// All fields are optional; sensible defaults are applied by DefaultOptions().
type Options struct {
	// TemplateDir is the directory searched for user Handlebars templates.
	// Partials are auto-registered from files with a leading '_' in the name.
	TemplateDir string
	// FontDir is scanned recursively for .ttf/.otf/.ttc files.
	// CJK fonts are auto-detected and a subsetting hint is applied.
	FontDir string
	// HTMLBackend selects the default HTML→PDF backend.
	// "chrome"  -> headless Chromium via CDP (good for modern CSS).
	// "wk" or "wkhtmltopdf" -> wkhtmltopdf binary (server/headless friendly).
	HTMLBackend string
	// ChromePath / WkhtmltopdfPath allow pinning specific binary paths.
	ChromePath      string
	WkhtmltopdfPath string
}

// DefaultOptions returns Options populated with conservative defaults.
// Environment variables are honoured for paths where applicable.
func DefaultOptions() Options {
	tmp := os.TempDir()
	return Options{
		TemplateDir:    filepath.Join(tmp, "pdfcore_templates"),
		FontDir:        "",
		HTMLBackend:    "chrome",
		ChromePath:     os.Getenv("CHROME_BIN"),
		WkhtmltopdfPath: os.Getenv("WKHTMLTOPDF"),
	}
}

// PDFCore is the top-level library handle. Create one instance per process
// and reuse it across goroutines – all public methods are safe for
// concurrent use.
type PDFCore struct {
	cfg       *config.Config
	templates *tpl.Engine
	html2pdf  *html2pdf.Engine
	fonts     *fonts.Manager
	gen       *generators.Service
	ops       *pdfops.Processor
	batch     *batch.Manager
}

// New constructs a PDFCore library instance.
// Pass DefaultOptions() unless you need custom paths.
func New(opts Options) *PDFCore {
	cfg := config.Load()
	if opts.TemplateDir != "" {
		cfg.Storage.TemplateDir = opts.TemplateDir
	}
	if opts.FontDir != "" {
		cfg.Fonts.Dir = opts.FontDir
	}
	if opts.HTMLBackend != "" {
		cfg.HTML2PDF.DefaultBackend = opts.HTMLBackend
	}
	if opts.ChromePath != "" {
		cfg.HTML2PDF.Chrome.Path = opts.ChromePath
	}
	if opts.WkhtmltopdfPath != "" {
		cfg.HTML2PDF.Wkhtmltopdf.Path = opts.WkhtmltopdfPath
	}
	os.MkdirAll(cfg.Storage.TemplateDir, 0755)

	tplEng := tpl.NewEngine(cfg.Storage.TemplateDir)
	_ = tplEng.LoadDir(cfg.Storage.TemplateDir)

	h2p := html2pdf.NewEngine(cfg.HTML2PDF)
	fm := fonts.NewManager(cfg.Fonts)
	_ = fm.Load()

	return &PDFCore{
		cfg:       cfg,
		templates: tplEng,
		html2pdf:  h2p,
		fonts:     fm,
		gen:       generators.NewService(cfg, tplEng, h2p, fm),
		ops:       pdfops.NewProcessor(),
		batch:     batch.NewManager(nil),
	}
}

// GenerateResult is returned by the Generate* family of methods.
type GenerateResult struct {
	Filename  string        // suggested filename
	Size      int           // PDF bytes
	PageCount int           // number of pages
	Elapsed   time.Duration // wall-clock generation time
	PDF       []byte        // raw PDF payload
}

// GenerateFromTemplate renders a built-in or user template with the given
// data map. The template id may be one of the built-in ids (invoice,
// contract, resume, report, certificate, business_card, meeting_minutes,
// receipt, quotation, delivery_order) or a user-registered template id.
func (p *PDFCore) GenerateFromTemplate(ctx context.Context, templateID string, data map[string]interface{}) (*GenerateResult, error) {
	if templateID == "" {
		return nil, apperr.InvalidParams("templateID is required")
	}
	return p.doGenerate(ctx, generators.GenerateRequest{
		Mode:       generators.ModeHTMLTemplate,
		TemplateID: templateID,
		Data:       data,
	})
}

// GenerateFromHTML converts an arbitrary HTML document into PDF.
// Modern CSS (flex/grid) is supported when the chrome backend is selected.
func (p *PDFCore) GenerateFromHTML(ctx context.Context, html string, optFns ...func(*html2pdf.Options)) (*GenerateResult, error) {
	if html == "" {
		return nil, apperr.InvalidParams("html is required")
	}
	opts := html2pdf.DefaultOptions()
	for _, fn := range optFns {
		fn(&opts)
	}
	return p.doGenerate(ctx, generators.GenerateRequest{
		Mode:        generators.ModeHTMLRaw,
		HTML:        html,
		HTMLOptions: opts,
	})
}

// GenerateFromURL renders a live web page to PDF.
// Note: this is not a general-purpose crawler; prefer GenerateFromHTML
// for content you control.
func (p *PDFCore) GenerateFromURL(ctx context.Context, url string, optFns ...func(*html2pdf.Options)) (*GenerateResult, error) {
	if url == "" {
		return nil, apperr.InvalidParams("url is required")
	}
	opts := html2pdf.DefaultOptions()
	for _, fn := range optFns {
		fn(&opts)
	}
	cv, ok := p.html2pdf.GetBackend(opts.Backend)
	if !ok {
		return nil, apperr.BackendUnavailable("backend not available")
	}
	start := time.Now()
	pdf, err := cv.ConvertFile(ctx, url, opts)
	if err != nil {
		return nil, err
	}
	return &GenerateResult{
		Filename:  "url.pdf",
		Size:      len(pdf),
		PageCount: 0,
		Elapsed:   time.Since(start),
		PDF:       pdf,
	}, nil
}

// StreamBuilder exposes a fluent, imperative API for assembling PDFs using
// absolute positioning and flow layout (auto-pagination).
//
//	b := core.NewStream()
//	b.AddText("Invoice", TextStyle{Size: 20, Bold: true})
//	b.AddTable(TableData{Headers: []string{"Item","Qty"}, Rows: rows})
//	pdf := b.Output()
type StreamBuilder struct {
	eng *layout.Engine
	fm  *fonts.Manager
}

// NewStream starts a new stream-layout document builder.
func (p *PDFCore) NewStream() *StreamBuilder {
	opt := elements.DefaultPageOption()
	return &StreamBuilder{
		eng: layout.NewEngine(p.fonts, opt),
		fm:  p.fonts,
	}
}

// AddText inserts a block of text. Long content is automatically wrapped
// across pages. See elements.TextStyle for formatting options.
func (s *StreamBuilder) AddText(text string, opts ...interface{}) *StreamBuilder {
	t := elements.TextElement{Content: text}
	if len(opts) > 0 {
		if o, ok := opts[0].(map[string]interface{}); ok {
			b, _ := json.Marshal(o)
			json.Unmarshal(b, &t)
		}
	}
	s.eng.AddText(t)
	return s
}

// AddImage embeds an image. `src` may be a file path or raw bytes.
func (s *StreamBuilder) AddImage(src interface{}, xMM, yMM, wMM, hMM float64) *StreamBuilder {
	img := elements.ImageElement{
		Position: elements.Position{X: xMM, Y: yMM},
		Width:    wMM,
		Height:   hMM,
	}
	switch v := src.(type) {
	case string:
		img.Path = v
		b, err := ioutil.ReadFile(v)
		if err == nil {
			img.Data = b
		}
	case []byte:
		img.Data = v
	}
	s.eng.AddImage(img)
	return s
}

// AddTable renders a table. Pass headers and a 2D slice of string cells.
// Tables automatically break across pages and repeat their header row.
func (s *StreamBuilder) AddTable(headers []string, rows [][]string) *StreamBuilder {
	cols := make([]elements.TableColumn, len(headers))
	for i, h := range headers {
		cols[i] = elements.TableColumn{
			Header:    h,
			Key:       fmt.Sprintf("c%d", i),
			AutoWidth: true,
		}
	}
	data := make([]map[string]interface{}, len(rows))
	for i, r := range rows {
		row := make(map[string]interface{}, len(cols))
		for j, c := range cols {
			if j < len(r) {
				row[c.Key] = r[j]
			}
		}
		data[i] = row
	}
	style := elements.DefaultTableStyle()
	style.ZebraStripe = true
	style.RepeatHeader = true
	t := elements.TableElement{
		Columns: cols,
		Data:    data,
		Style:   style,
	}
	s.eng.AddTable(t)
	return s
}

// Ln adds vertical space.
func (s *StreamBuilder) Ln(mm float64) *StreamBuilder { s.eng.Ln(mm); return s }

// PageBreak forces a new page.
func (s *StreamBuilder) PageBreak() *StreamBuilder { s.eng.AddPage(); return s }

// AddQRCode places a QR-code at (x, y) with the given side length.
func (s *StreamBuilder) AddQRCode(content string, xMM, yMM, sizeMM float64) *StreamBuilder {
	s.eng.AddQRCode(elements.QRCodeElement{
		Position: elements.Position{X: xMM, Y: yMM},
		Size:     sizeMM,
		Content:  content,
	})
	return s
}

// Output serialises the document to PDF bytes.
func (s *StreamBuilder) Output() ([]byte, error) { return s.eng.Output() }

// PageCount returns the number of pages laid out so far.
func (s *StreamBuilder) PageCount() int { return s.eng.PageCount() }

// --- PDF operations -------------------------------------------------------

// Merge concatenates multiple PDFs into a single document, preserving
// each page in order.
func (p *PDFCore) Merge(pdfs ...[]byte) ([]byte, error) {
	if len(pdfs) < 2 {
		return nil, apperr.InvalidParams("need at least 2 pdfs")
	}
	return p.ops.Merge(pdfs)
}

// Split divides pages per explicit ranges [start,end] or per chunk size.
func (p *PDFCore) Split(pdf []byte, opts pdfops.SplitOptions) ([][]byte, error) {
	if len(pdf) == 0 {
		return nil, apperr.InvalidParams("empty pdf")
	}
	return p.ops.Split(pdf, opts)
}

// SplitChunk groups pages into chunks of n.
func SplitChunk(n int) pdfops.SplitOptions { return pdfops.SplitOptions{EveryNPages: n} }

// SplitRange splits by explicit page ranges, e.g. "1-3,5,7-10".
func SplitRange(ranges [][2]int) pdfops.SplitOptions { return pdfops.SplitOptions{PageRanges: ranges} }

// Compress attempts to reduce file size. Returns the (possibly unchanged)
// smaller document. Quality is 1-100; 50 is a sensible default.
func (p *PDFCore) Compress(pdf []byte, quality int) ([]byte, error) {
	if quality <= 0 {
		quality = 50
	}
	return p.ops.Compress(pdf, quality)
}

// Permissions describes which user-level operations are permitted after
// opening an encrypted PDF.
type Permissions = pdfops.Permissions

// Encrypt secures a PDF with AES and the provided user password.
// Owner password defaults to userPassword + "_owner" if empty.
// keyBits should be 128 or 256 (default 256).
func (p *PDFCore) Encrypt(pdf []byte, userPassword string, keyBits int, perms Permissions) ([]byte, error) {
	if userPassword == "" {
		return nil, apperr.InvalidParams("userPassword is required")
	}
	if keyBits <= 0 {
		keyBits = 256
	}
	owner := userPassword + "_owner"
	return p.ops.Encrypt(pdf, pdfops.EncryptionOptions{
		UserPassword:  userPassword,
		OwnerPassword: owner,
		KeyLength:     keyBits,
		Permissions:   perms,
	})
}

// Decrypt strips encryption using the supplied password.
func (p *PDFCore) Decrypt(pdf []byte, password string) ([]byte, error) {
	return p.ops.Decrypt(pdf, password)
}

// WatermarkText overlays the specified text diagonally on every page.
// opacity should be between 0 (invisible) and 1 (opaque); 0.3 is typical.
func (p *PDFCore) WatermarkText(pdf []byte, text string, opacity float64) ([]byte, error) {
	if text == "" {
		return nil, apperr.InvalidParams("text is required")
	}
	if opacity <= 0 {
		opacity = 0.3
	}
	return p.ops.Watermark(pdf, pdfops.WatermarkOptions{
		Text:    text,
		Opacity: opacity,
	})
}

// WatermarkImage overlays an image on every page.
func (p *PDFCore) WatermarkImage(pdf, image []byte, opacity float64) ([]byte, error) {
	if len(image) == 0 {
		return nil, apperr.InvalidParams("image is required")
	}
	return p.ops.Watermark(pdf, pdfops.WatermarkOptions{
		ImageData: image,
		Opacity:   opacity,
	})
}

// OCRResult contains recognised text and metadata.
type OCRResult = pdfops.OCRResult

// OCR runs Tesseract over the document and returns recognised text.
// lang defaults to "eng+chi_sim" for mixed Chinese/English documents.
// Requires `tesseract` binary on PATH.
func (p *PDFCore) OCR(pdf []byte, lang string, pages []int) (*OCRResult, error) {
	if lang == "" {
		lang = "eng+chi_sim"
	}
	return p.ops.OCR(pdf, lang, pages)
}

// Sign attaches a digital-signature placeholder with the given metadata.
func (p *PDFCore) Sign(pdf []byte, reason, location, contact string) ([]byte, error) {
	return p.ops.Sign(pdf, pdfops.SignOptions{
		Reason:   reason,
		Location: location,
		Contact:  contact,
	})
}

// Info returns PDF metadata and page information.
func (p *PDFCore) Info(pdf []byte) (*pdfops.PDFInfo, error) {
	return p.ops.GetInfo(pdf)
}

// ExtractText returns the embedded text layer of the PDF.
// (This is not OCR – for scanned documents use OCR().)
func (p *PDFCore) ExtractText(pdf []byte, pages []int) (string, error) {
	return p.ops.ExtractText(pdf, pages)
}

// ExtractImages returns raster images embedded in the PDF.
func (p *PDFCore) ExtractImages(pdf []byte) ([][]byte, error) {
	return p.ops.GetImages(pdf)
}

// ExtractAttachments returns files attached to the PDF keyed by filename.
func (p *PDFCore) ExtractAttachments(pdf []byte) (map[string][]byte, error) {
	return p.ops.ExtractAttachments(pdf)
}

// --- Built-in templates ---------------------------------------------------

// BuiltinTemplate is metadata for a bundled template.
type BuiltinTemplate struct {
	ID          string                 `json:"id"`
	Name        string                 `json:"name"`
	Category    string                 `json:"category"`
	Description string                 `json:"description"`
	Schema      map[string]interface{} `json:"schema,omitempty"`
}

// ListBuiltinTemplates returns metadata for every template bundled with
// the library. IDs returned here are accepted by GenerateFromTemplate.
func (p *PDFCore) ListBuiltinTemplates() []BuiltinTemplate {
	raw := generators.ListBuiltinTemplates()
	out := make([]BuiltinTemplate, 0, len(raw))
	for _, r := range raw {
		b, _ := json.Marshal(r)
		var t BuiltinTemplate
		json.Unmarshal(b, &t)
		out = append(out, t)
	}
	return out
}

// --- Batch generation -----------------------------------------------------

// BatchJob tracks a bulk generation run (alias for internal type).
type BatchJob = batch.BatchTask

// BatchCreate queues a batch of (template + data) items for generation.
// concurrency controls parallelism; 0 means "use sensible default (4)".
func (p *PDFCore) BatchCreate(templateID string, items []map[string]interface{}, concurrency int) (*BatchJob, error) {
	if templateID == "" {
		return nil, apperr.InvalidParams("templateID is required")
	}
	if concurrency <= 0 {
		concurrency = 4
	}
	return p.batch.Create(templateID, items, batch.BatchOptions{Concurrency: concurrency})
}

// BatchRun starts (or resumes) the batch.
func (p *PDFCore) BatchRun(ctx context.Context, jobID string, generateFn func(map[string]interface{}) ([]byte, error)) error {
	return p.batch.Run(ctx, jobID, generateFn)
}

// BatchProgress returns the current state for a job:
// progressPct (0-100), processed count, succeeded count, failed count.
func (p *PDFCore) BatchProgress(jobID string) (progressPct float64, processed, succeeded, failed int) {
	return p.batch.GetProgress(jobID)
}

// BatchRetryFailed re-runs only the items that failed in a previous run.
func (p *PDFCore) BatchRetryFailed(ctx context.Context, jobID string, generateFn func(map[string]interface{}) ([]byte, error)) error {
	return p.batch.RetryFailed(ctx, jobID, generateFn)
}

// BatchCancel cancels a batch job.
func (p *PDFCore) BatchCancel(jobID string) bool {
	return p.batch.Cancel(jobID)
}

// BatchList returns all batch jobs for a user (empty string for all).
func (p *PDFCore) BatchList(userID string) []*BatchJob {
	return p.batch.List(userID)
}

// BatchSaveOutputs writes every successful PDF to `dir` as NNNNN.pdf.
// Returns the number of files written.
func (p *PDFCore) BatchSaveOutputs(jobID, dir string) (int, error) {
	outs, err := p.batch.CollectOutputs(jobID)
	if err != nil {
		return 0, err
	}
	if err := os.MkdirAll(dir, 0755); err != nil {
		return 0, fmt.Errorf("mkdir: %w", err)
	}
	n := 0
	for i, pdf := range outs {
		if len(pdf) == 0 {
			continue
		}
		fp := filepath.Join(dir, fmt.Sprintf("%05d.pdf", i+1))
		if werr := ioutil.WriteFile(fp, pdf, 0644); werr == nil {
			n++
		}
	}
	return n, nil
}

// --- internal helpers -----------------------------------------------------

func (p *PDFCore) doGenerate(ctx context.Context, req generators.GenerateRequest) (*GenerateResult, error) {
	r, err := p.gen.Generate(ctx, req, "library", "local")
	if err != nil {
		return nil, err
	}
	return &GenerateResult{
		Filename:  r.Filename,
		Size:      int(r.Size),
		PageCount: r.PageCount,
		Elapsed:   r.Elapsed,
		PDF:       r.PDF,
	}, nil
}

// --- fonts ---------------------------------------------------------------

// FontInfo describes a registered font.
type FontInfo = fonts.FontInfo

// ListFonts returns every font currently known to the engine.
func (p *PDFCore) ListFonts() []*FontInfo { return p.fonts.List() }

// --- re-exports for convenience ------------------------------------------

// TextOptions configures AddText() in the StreamBuilder.
// Kept here to reduce surface area of imports for library consumers.
type TextOptions = map[string]interface{}

// base64Decode decodes a data-URI aware base64 string.
func base64Decode(s string) ([]byte, error) {
	if idx := strings.Index(s, ","); idx >= 0 {
		s = s[idx+1:]
	}
	return base64.StdEncoding.DecodeString(s)
}
