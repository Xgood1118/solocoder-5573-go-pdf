package generators

import (
	"context"
	"encoding/json"
	"fmt"
	"image/color"
	"path/filepath"
	"strings"
	"time"

	apperr "github.com/pdfmaster/pdfcore/internal/errors"
	"github.com/pdfmaster/pdfcore/internal/config"
	"github.com/pdfmaster/pdfcore/internal/elements"
	"github.com/pdfmaster/pdfcore/internal/fonts"
	"github.com/pdfmaster/pdfcore/internal/html2pdf"
	"github.com/pdfmaster/pdfcore/internal/layout"
	"github.com/pdfmaster/pdfcore/internal/logger"
	"github.com/pdfmaster/pdfcore/internal/pdfops"
	tpl "github.com/pdfmaster/pdfcore/internal/template"
	"github.com/pdfmaster/pdfcore/internal/utils"
)

type GenerateMode string

const (
	ModeHTMLTemplate GenerateMode = "html_template"
	ModeHTMLRaw      GenerateMode = "html_raw"
	ModeStream       GenerateMode = "stream"
	ModeData         GenerateMode = "data"
)

type GenerateRequest struct {
	Mode        GenerateMode           `json:"mode"`
	TemplateID  string                 `json:"template_id,omitempty"`
	HTML        string                 `json:"html,omitempty"`
	Data        map[string]interface{} `json:"data,omitempty"`
	HTMLOptions html2pdf.Options       `json:"html_options,omitempty"`
	PageOption  elements.PageOption    `json:"page_option,omitempty"`
	Header      string                 `json:"header,omitempty"`
	Footer      string                 `json:"footer,omitempty"`
	Watermark   *elements.Watermark    `json:"watermark,omitempty"`
	PostProcess *PostProcessOptions    `json:"post_process,omitempty"`
	OutputName  string                 `json:"output_name,omitempty"`
	Stream      *StreamConfig          `json:"stream,omitempty"`
}

type StreamConfig struct {
	Elements []StreamElement `json:"elements"`
}

type StreamElement struct {
	Type   string                 `json:"type"`
	Config map[string]interface{} `json:"config"`
}

type PostProcessOptions struct {
	Encrypt      *pdfops.EncryptionOptions `json:"encrypt,omitempty"`
	Watermark    *pdfops.WatermarkOptions  `json:"watermark,omitempty"`
	Compress     bool                     `json:"compress,omitempty"`
	Sign         *pdfops.SignOptions      `json:"sign,omitempty"`
	CompressLevel int                     `json:"compress_level,omitempty"`
}

type GenerateResult struct {
	PDF      []byte `json:"-"`
	Filename string `json:"filename"`
	Size     int64  `json:"size"`
	PageCount int   `json:"page_count"`
	Elapsed  time.Duration `json:"elapsed"`
}

type Service struct {
	cfg       *config.Config
	templates *tpl.Engine
	html2pdf  *html2pdf.Engine
	fonts     *fonts.Manager
	ops       *pdfops.Processor
}

func NewService(cfg *config.Config, tplEng *tpl.Engine, h2p *html2pdf.Engine, fm *fonts.Manager) *Service {
	for id, t := range builtinTemplates {
		var schema *tpl.TemplateSchema
		if t.Schema != nil {
			b, _ := json.Marshal(t.Schema)
			_ = json.Unmarshal(b, &schema)
		}
		_ = tplEng.RegisterLayout(id, t.HTML, "", nil, schema)
	}
	return &Service{
		cfg:       cfg,
		templates: tplEng,
		html2pdf:  h2p,
		fonts:     fm,
		ops:       pdfops.NewProcessor(),
	}
}

func (s *Service) Generate(ctx context.Context, req GenerateRequest, userID, userIP string) (*GenerateResult, error) {
	start := time.Now()
	var pdf []byte
	var err error
	switch req.Mode {
	case ModeHTMLTemplate, "":
		pdf, err = s.generateFromTemplate(ctx, req)
	case ModeHTMLRaw:
		pdf, err = s.generateFromHTML(ctx, req)
	case ModeStream:
		pdf, err = s.generateFromStream(ctx, req)
	case ModeData:
		pdf, err = s.generateFromData(ctx, req)
	default:
		return nil, apperr.InvalidParams("unknown mode: " + string(req.Mode))
	}
	if err != nil {
		return nil, err
	}
	if req.PostProcess != nil {
		pdf, err = s.applyPostProcess(pdf, *req.PostProcess)
		if err != nil {
			return nil, err
		}
	}
	filename := req.OutputName
	if filename == "" {
		ts := time.Now().Format("20060102150405")
		filename = fmt.Sprintf("pdf_%s_%s.pdf", ts, utils.RandomString(4))
	}
	if !strings.HasSuffix(strings.ToLower(filename), ".pdf") {
		filename += ".pdf"
	}
	dataBytes, _ := json.Marshal(req.Data)
	dataHash := utils.MD5Hash(dataBytes)
	logger.RecordAudit(logger.AuditEntry{
		UserID:      userID,
		UserIP:      userIP,
		Action:      "pdf_generate",
		TemplateID:  req.TemplateID,
		DataHash:    dataHash,
		Success:     err == nil,
		DurationMs:  time.Since(start).Milliseconds(),
		OutputSize:  int64(len(pdf)),
		ErrorMsg:    func() string { if err != nil { return err.Error() }; return "" }(),
		Extra:       map[string]interface{}{"mode": req.Mode, "pages": estimatePages(pdf)},
	})
	return &GenerateResult{
		PDF:      pdf,
		Filename: filename,
		Size:     int64(len(pdf)),
		PageCount: estimatePages(pdf),
		Elapsed:  time.Since(start),
	}, nil
}

func estimatePages(data []byte) int {
	s := string(data)
	c := strings.Count(s, "/Type /Page")
	c -= strings.Count(s, "/Type /Pages")
	if c <= 0 {
		return 1
	}
	return c
}

func (s *Service) generateFromTemplate(ctx context.Context, req GenerateRequest) ([]byte, error) {
	if req.TemplateID == "" {
		return nil, apperr.InvalidParams("template_id required")
	}
	if IsStreamTemplate(req.TemplateID) {
		if pdf, err := RenderStreamTemplate(req.TemplateID, s.fonts, req.Data); err == nil && len(pdf) > 0 {
			return pdf, nil
		}
	}
	if !s.templates.Has(req.TemplateID) {
		return nil, apperr.TemplateNotFound(req.TemplateID)
	}
	html, verrs, err := s.templates.Render(req.TemplateID, req.Data)
	if err != nil {
		if len(verrs) > 0 {
			b, _ := json.Marshal(verrs)
			return nil, apperr.InvalidParamsDetail("schema validation failed", string(b))
		}
		return nil, err
	}
	opts := req.HTMLOptions
	if opts.Backend == "" {
		opts.Backend = html2pdf.Backend(s.cfg.HTML2PDF.DefaultBackend)
	}
	if req.Header != "" {
		opts.HeaderHTML = req.Header
	}
	if req.Footer != "" {
		opts.FooterHTML = req.Footer
	}
	pdf, herr := s.html2pdf.Convert(ctx, []byte(html), opts)
	if herr == nil && len(pdf) > 0 {
		return pdf, nil
	}
	return s.fallbackHTMLToPDF(html, req)
}

func (s *Service) fallbackHTMLToPDF(html string, req GenerateRequest) ([]byte, error) {
	text := htmlToPlainText(html)
	e := newStreamEngine(s.fonts)
	title := ""
	if req.TemplateID != "" {
		title = strings.ToUpper(req.TemplateID)
	}
	if title != "" {
		e.AddText(mkText(title, 20, true, elements.HAlignCenter, color.RGBA{30, 80, 160, 255}))
		e.Ln(3)
	}
	if text != "" {
		e.AddText(mkText(text, 11, false, elements.HAlignLeft))
	} else {
		e.AddText(mkText("(no content)", 11, false, elements.HAlignCenter, color.RGBA{150, 150, 150, 255}))
	}
	return e.Output()
}

func htmlToPlainText(html string) string {
	var b strings.Builder
	inTag := false
	for i := 0; i < len(html); i++ {
		c := html[i]
		if c == '<' {
			inTag = true
			continue
		}
		if c == '>' {
			inTag = false
			continue
		}
		if !inTag {
			b.WriteByte(c)
		}
	}
	t := b.String()
	t = strings.ReplaceAll(t, "&nbsp;", " ")
	t = strings.ReplaceAll(t, "&amp;", "&")
	t = strings.ReplaceAll(t, "&lt;", "<")
	t = strings.ReplaceAll(t, "&gt;", ">")
	t = strings.ReplaceAll(t, "&quot;", `"`)
	t = strings.TrimSpace(t)
	return t
}

func (s *Service) generateFromHTML(ctx context.Context, req GenerateRequest) ([]byte, error) {
	if req.HTML == "" {
		return nil, apperr.InvalidParams("html required")
	}
	opts := req.HTMLOptions
	if opts.Backend == "" {
		opts.Backend = html2pdf.Backend(s.cfg.HTML2PDF.DefaultBackend)
	}
	if req.Header != "" {
		opts.HeaderHTML = req.Header
	}
	if req.Footer != "" {
		opts.FooterHTML = req.Footer
	}
	pdf, err := s.html2pdf.Convert(ctx, []byte(req.HTML), opts)
	if err == nil && len(pdf) > 0 {
		return pdf, nil
	}
	return s.fallbackHTMLToPDF(req.HTML, req)
}

func (s *Service) generateFromStream(ctx context.Context, req GenerateRequest) ([]byte, error) {
	if req.Stream == nil || len(req.Stream.Elements) == 0 {
		return nil, apperr.InvalidParams("stream elements required")
	}
	opt := req.PageOption
	if opt.PageWidthMM[0] == 0 {
		opt = elements.DefaultPageOption()
	}
	eng := layout.NewEngine(s.fonts, opt)
	if req.Header != "" {
		eng.SetHeader(func(p, t int) interface{} { return req.Header })
	}
	if req.Footer != "" {
		eng.SetFooter(func(p, t int) interface{} {
			f := strings.ReplaceAll(req.Footer, "{page}", fmt.Sprintf("%d", p))
			f = strings.ReplaceAll(f, "{total}", fmt.Sprintf("%d", t))
			return f
		})
	}
	if req.Watermark != nil {
		eng.SetWatermark(req.Watermark)
	}
	for _, el := range req.Stream.Elements {
		if err := applyStreamElement(eng, el); err != nil {
			return nil, apperr.PDFGeneration("stream element: "+el.Type, err)
		}
	}
	return eng.Output()
}

func applyStreamElement(eng *layout.Engine, el StreamElement) error {
	cfgJSON, _ := json.Marshal(el.Config)
	switch strings.ToLower(el.Type) {
	case "text":
		var t elements.TextElement
		json.Unmarshal(cfgJSON, &t)
		t.AutoPageBreak = true
		t.AutoWrap = true
		eng.AddText(t)
	case "image":
		var img elements.ImageElement
		json.Unmarshal(cfgJSON, &img)
		eng.AddImage(img)
	case "table":
		var tbl elements.TableElement
		json.Unmarshal(cfgJSON, &tbl)
		tbl.Style = elements.DefaultTableStyle()
		eng.AddTable(tbl)
	case "line":
		var l elements.LineElement
		json.Unmarshal(cfgJSON, &l)
		eng.AddLine(l)
	case "rect", "rectangle":
		var r elements.RectElement
		json.Unmarshal(cfgJSON, &r)
		eng.AddRect(r)
	case "circle":
		var c elements.CircleElement
		json.Unmarshal(cfgJSON, &c)
		eng.AddCircle(c)
	case "link":
		var l elements.LinkElement
		json.Unmarshal(cfgJSON, &l)
		eng.AddLink(l)
	case "qrcode", "qr":
		var q elements.QRCodeElement
		json.Unmarshal(cfgJSON, &q)
		eng.AddQRCode(q)
	case "bookmark":
		var b elements.BookmarkElement
		json.Unmarshal(cfgJSON, &b)
		eng.AddBookmark(b)
	case "annotation", "annot":
		var a elements.AnnotationElement
		json.Unmarshal(cfgJSON, &a)
		eng.AddAnnotation(a)
	case "attachment":
		var a elements.AttachmentElement
		json.Unmarshal(cfgJSON, &a)
		eng.AddAttachment(a)
	case "ln", "newline":
		var h float64 = 5
		if v, ok := el.Config["height"]; ok {
			if f, ok := v.(float64); ok {
				h = f
			}
		}
		eng.Ln(h)
	case "pagebreak":
		eng.AddPage()
	default:
		return fmt.Errorf("unknown element type: %s", el.Type)
	}
	return nil
}

func (s *Service) generateFromData(ctx context.Context, req GenerateRequest) ([]byte, error) {
	tpl := selectBuiltinTemplate(req.TemplateID)
	if tpl == nil {
		return nil, apperr.TemplateNotFound(req.TemplateID)
	}
	rendered, err := tpl.Render(req.Data)
	if err != nil {
		return nil, apperr.TemplateCompile("builtin template", err)
	}
	opts := req.HTMLOptions
	if opts.Backend == "" {
		opts.Backend = html2pdf.Backend(s.cfg.HTML2PDF.DefaultBackend)
	}
	return s.html2pdf.Convert(ctx, []byte(rendered), opts)
}

func (s *Service) applyPostProcess(pdf []byte, opts PostProcessOptions) ([]byte, error) {
	var err error
	if opts.Watermark != nil {
		pdf, err = s.ops.Watermark(pdf, *opts.Watermark)
		if err != nil {
			return nil, err
		}
	}
	if opts.Compress {
		level := opts.CompressLevel
		if level == 0 {
			level = 6
		}
		pdf, err = s.ops.Compress(pdf, level)
		if err != nil {
			return nil, err
		}
	}
	if opts.Encrypt != nil {
		pdf, err = s.ops.Encrypt(pdf, *opts.Encrypt)
		if err != nil {
			return nil, err
		}
	}
	if opts.Sign != nil {
		pdf, err = s.ops.Sign(pdf, *opts.Sign)
		if err != nil {
			return nil, err
		}
	}
	return pdf, nil
}

func (s *Service) Processor() *pdfops.Processor { return s.ops }

func (s *Service) SaveOutput(filename string, data []byte) (string, error) {
	dir := s.cfg.Storage.OutputDir
	if err := utils.EnsureDir(dir); err != nil {
		return "", err
	}
	full := filepath.Join(dir, utils.SanitizeFilename(filename))
	return full, nil
}
