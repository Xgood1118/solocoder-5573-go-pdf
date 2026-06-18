package html2pdf

import (
	"bytes"
	"context"
	"fmt"
	"io/ioutil"
	"os"
	"os/exec"
	"time"

	apperr "github.com/pdfmaster/pdfcore/internal/errors"
	"github.com/pdfmaster/pdfcore/internal/config"
	"github.com/pdfmaster/pdfcore/internal/logger"
	"github.com/pdfmaster/pdfcore/internal/utils"
)

type Backend string

const (
	BackendChrome   Backend = "chrome"
	BackendWkhtml   Backend = "wkhtmltopdf"
)

type PageSize struct {
	WidthMM  float64
	HeightMM float64
}

var (
	PageSizeA4     = PageSize{210, 297}
	PageSizeLetter = PageSize{216, 279}
	PageSizeLegal  = PageSize{216, 356}
)

type Options struct {
	Backend         Backend       `json:"backend,omitempty"`
	PageSize        PageSize      `json:"page_size"`
	MarginTop       float64       `json:"margin_top"`
	MarginBottom    float64       `json:"margin_bottom"`
	MarginLeft      float64       `json:"margin_left"`
	MarginRight     float64       `json:"margin_right"`
	Landscape       bool          `json:"landscape"`
	DPI             int           `json:"dpi"`
	Scale           float64       `json:"scale"`
	PrintBackground bool          `json:"print_background"`
	HeaderHTML      string        `json:"header_html"`
	FooterHTML      string        `json:"footer_html"`
	WaitForSelector string        `json:"wait_for_selector"`
	WaitForMs       int           `json:"wait_for_ms"`
	Timeout         time.Duration `json:"-"`
	NoSandbox       bool          `json:"no_sandbox"`
	ExtraArgs       []string      `json:"extra_args"`
}

func DefaultOptions() Options {
	return Options{
		PageSize:        PageSizeA4,
		DPI:             96,
		Scale:           1.0,
		PrintBackground: true,
		Timeout:         60 * time.Second,
		MarginTop:       10,
		MarginBottom:    10,
		MarginLeft:      10,
		MarginRight:     10,
	}
}

type Converter interface {
	Convert(ctx context.Context, html []byte, opts Options) ([]byte, error)
	ConvertFile(ctx context.Context, urlOrHTML string, opts Options) ([]byte, error)
	Available() bool
}

type Engine struct {
	cfg        config.HTML2PDFConfig
	converters map[Backend]Converter
}

func NewEngine(cfg config.HTML2PDFConfig) *Engine {
	e := &Engine{
		cfg:        cfg,
		converters: make(map[Backend]Converter),
	}
	e.converters[BackendChrome] = NewChromeConverter(cfg.Chrome)
	e.converters[BackendWkhtml] = NewWkhtmlConverter(cfg.Wkhtmltopdf)
	return e
}

func (e *Engine) GetBackend(b Backend) (Converter, bool) {
	if b == "" {
		b = Backend(e.cfg.DefaultBackend)
	}
	c, ok := e.converters[b]
	return c, ok
}

func (e *Engine) Convert(ctx context.Context, html []byte, opts Options) ([]byte, error) {
	if opts.Backend == "" {
		opts.Backend = Backend(e.cfg.DefaultBackend)
	}
	c, ok := e.converters[opts.Backend]
	if !ok {
		return nil, apperr.BadRequest("unknown backend: " + string(opts.Backend))
	}
	if !c.Available() {
		for b, cc := range e.converters {
			if cc.Available() {
				logger.Warn("backend unavailable, fallback", map[string]interface{}{
					"requested": opts.Backend,
					"fallback":  b,
				})
				opts.Backend = b
				c = cc
				break
			}
		}
		if !c.Available() {
			return nil, apperr.BackendUnavailable("no html2pdf backends available (chrome/wkhtmltopdf not installed). Install Google Chrome or wkhtmltopdf and restart server.")
		}
	}
	logger.Info("html2pdf convert", map[string]interface{}{
		"backend": opts.Backend,
		"size":    len(html),
	})
	return c.Convert(ctx, html, opts)
}

func (e *Engine) ConvertFile(ctx context.Context, urlOrPath string, opts Options) ([]byte, error) {
	if opts.Backend == "" {
		opts.Backend = Backend(e.cfg.DefaultBackend)
	}
	c, ok := e.converters[opts.Backend]
	if !ok {
		return nil, apperr.BadRequest("unknown backend: " + string(opts.Backend))
	}
	if !c.Available() {
		for b, cc := range e.converters {
			if cc.Available() {
				logger.Warn("backend unavailable, fallback", map[string]interface{}{
					"requested": opts.Backend,
					"fallback":  b,
				})
				opts.Backend = b
				c = cc
				break
			}
		}
		if !c.Available() {
			return nil, apperr.BackendUnavailable("no html2pdf backends available (chrome/wkhtmltopdf not installed). Install Google Chrome or wkhtmltopdf and restart server.")
		}
	}
	logger.Info("html2pdf convertFile", map[string]interface{}{
		"backend": opts.Backend,
		"target":  urlOrPath,
	})
	return c.ConvertFile(ctx, urlOrPath, opts)
}

type ChromeConverter struct {
	cfg config.ChromeConfig
}

func NewChromeConverter(cfg config.ChromeConfig) *ChromeConverter {
	return &ChromeConverter{cfg: cfg}
}

func (c *ChromeConverter) findChrome() string {
	if c.cfg.Path != "" {
		return c.cfg.Path
	}
	candidates := []string{
		"google-chrome",
		"google-chrome-stable",
		"chromium",
		"chromium-browser",
		"chrome",
		`C:\Program Files\Google\Chrome\Application\chrome.exe`,
		`C:\Program Files (x86)\Google\Chrome\Application\chrome.exe`,
		`C:\Program Files\Microsoft\Edge\Application\msedge.exe`,
	}
	for _, p := range candidates {
		if _, err := exec.LookPath(p); err == nil {
			return p
		}
	}
	return ""
}

func (c *ChromeConverter) Available() bool {
	return c.findChrome() != ""
}

func (c *ChromeConverter) ConvertFile(ctx context.Context, urlOrHTML string, opts Options) ([]byte, error) {
	if utils.FileExists(urlOrHTML) {
		html, _ := ioutil.ReadFile(urlOrHTML)
		return c.Convert(ctx, html, opts)
	}
	if len(urlOrHTML) >= 4 && urlOrHTML[:4] == "http" {
		return c.convertURL(ctx, urlOrHTML, opts)
	}
	return c.Convert(ctx, []byte(urlOrHTML), opts)
}

func (c *ChromeConverter) Convert(ctx context.Context, html []byte, opts Options) ([]byte, error) {
	tmp, path, err := utils.TempFile("html2pdf_", ".html")
	if err != nil {
		return nil, apperr.HTML2PDF("create temp", err)
	}
	tmp.Write(html)
	tmp.Close()
	defer os.Remove(path)
	return c.convertURL(ctx, "file://"+path, opts)
}

func (c *ChromeConverter) convertURL(ctx context.Context, url string, opts Options) ([]byte, error) {
	chrome := c.findChrome()
	if chrome == "" {
		return nil, apperr.BackendUnavailable("chrome not found")
	}
	_, outPath, err := utils.TempFile("pdfout_", ".pdf")
	if err != nil {
		return nil, apperr.HTML2PDF("create output", err)
	}
	defer os.Remove(outPath)
	w := opts.PageSize.WidthMM
	h := opts.PageSize.HeightMM
	if opts.Landscape {
		w, h = h, w
	}
	args := []string{
		"--headless",
		"--disable-gpu",
		"--hide-scrollbars",
		"--print-to-pdf=" + outPath,
		"--print-to-pdf-no-header",
		fmt.Sprintf("--window-size=%d,%d", int(w*3.78), int(h*3.78)),
	}
	if c.cfg.NoSandbox {
		args = append(args, "--no-sandbox", "--disable-setuid-sandbox")
	}
	args = append(args, opts.ExtraArgs...)
	args = append(args, url)
	timeout := opts.Timeout
	if timeout == 0 {
		timeout = c.cfg.Timeout
	}
	cmdCtx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	cmd := exec.CommandContext(cmdCtx, chrome, args...)
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		return nil, apperr.HTML2PDF("chrome exec: "+stderr.String(), err)
	}
	b, err := ioutil.ReadFile(outPath)
	if err != nil {
		return nil, apperr.HTML2PDF("read output", err)
	}
	if len(b) == 0 {
		return nil, apperr.HTML2PDF("empty pdf produced", fmt.Errorf("zero bytes"))
	}
	return b, nil
}

type WkhtmlConverter struct {
	cfg config.WkhtmltopdfConfig
}

func NewWkhtmlConverter(cfg config.WkhtmltopdfConfig) *WkhtmlConverter {
	return &WkhtmlConverter{cfg: cfg}
}

func (w *WkhtmlConverter) findWkhtmltopdf() string {
	if w.cfg.Path != "" {
		if _, err := exec.LookPath(w.cfg.Path); err == nil {
			return w.cfg.Path
		}
	}
	candidates := []string{
		"wkhtmltopdf",
		`C:\Program Files\wkhtmltopdf\bin\wkhtmltopdf.exe`,
		`C:\Program Files (x86)\wkhtmltopdf\bin\wkhtmltopdf.exe`,
		"/usr/local/bin/wkhtmltopdf",
		"/usr/bin/wkhtmltopdf",
	}
	for _, p := range candidates {
		if _, err := exec.LookPath(p); err == nil {
			return p
		}
	}
	return ""
}

func (w *WkhtmlConverter) Available() bool {
	return w.findWkhtmltopdf() != ""
}

func (w *WkhtmlConverter) ConvertFile(ctx context.Context, urlOrHTML string, opts Options) ([]byte, error) {
	if utils.FileExists(urlOrHTML) {
		html, _ := ioutil.ReadFile(urlOrHTML)
		return w.Convert(ctx, html, opts)
	}
	if len(urlOrHTML) >= 4 && urlOrHTML[:4] == "http" {
		return w.convertURL(ctx, urlOrHTML, opts)
	}
	return w.Convert(ctx, []byte(urlOrHTML), opts)
}

func (w *WkhtmlConverter) Convert(ctx context.Context, html []byte, opts Options) ([]byte, error) {
	tmp, path, err := utils.TempFile("wkhtml_", ".html")
	if err != nil {
		return nil, apperr.HTML2PDF("create temp", err)
	}
	tmp.Write(html)
	tmp.Close()
	defer os.Remove(path)
	return w.convertURL(ctx, path, opts)
}

func (w *WkhtmlConverter) convertURL(ctx context.Context, url string, opts Options) ([]byte, error) {
	bin := w.findWkhtmltopdf()
	if bin == "" {
		return nil, apperr.BackendUnavailable("wkhtmltopdf not found")
	}
	_, outPath, err := utils.TempFile("wkpdf_", ".pdf")
	if err != nil {
		return nil, apperr.HTML2PDF("create output", err)
	}
	defer os.Remove(outPath)
	args := []string{
		"--encoding", "UTF-8",
		"--page-size", "A4",
		"--dpi", fmt.Sprintf("%d", opts.DPI),
		"--margin-top", fmt.Sprintf("%f", opts.MarginTop),
		"--margin-bottom", fmt.Sprintf("%f", opts.MarginBottom),
		"--margin-left", fmt.Sprintf("%f", opts.MarginLeft),
		"--margin-right", fmt.Sprintf("%f", opts.MarginRight),
	}
	if opts.Landscape {
		args = append(args, "--orientation", "Landscape")
	}
	if opts.PrintBackground {
		args = append(args, "--print-media-type")
	}
	if opts.HeaderHTML != "" {
		args = append(args, "--header-html", opts.HeaderHTML)
	}
	if opts.FooterHTML != "" {
		args = append(args, "--footer-html", opts.FooterHTML)
	}
	args = append(args, opts.ExtraArgs...)
	args = append(args, url, outPath)
	timeout := opts.Timeout
	if timeout == 0 {
		timeout = w.cfg.Timeout
	}
	cmdCtx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	cmd := exec.CommandContext(cmdCtx, bin, args...)
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		return nil, apperr.HTML2PDF("wkhtmltopdf exec: "+stderr.String(), err)
	}
	b, err := ioutil.ReadFile(outPath)
	if err != nil {
		return nil, apperr.HTML2PDF("read output", err)
	}
	return b, nil
}
