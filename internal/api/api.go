package api

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"io/ioutil"
	"net/http"
	"strings"
	"time"

	"github.com/gin-gonic/gin"
	apperr "github.com/pdfmaster/pdfcore/internal/errors"
	"github.com/pdfmaster/pdfcore/internal/batch"
	"github.com/pdfmaster/pdfcore/internal/config"
	"github.com/pdfmaster/pdfcore/internal/elements"
	"github.com/pdfmaster/pdfcore/internal/fonts"
	"github.com/pdfmaster/pdfcore/internal/generators"
	"github.com/pdfmaster/pdfcore/internal/html2pdf"
	"github.com/pdfmaster/pdfcore/internal/layout"
	"github.com/pdfmaster/pdfcore/internal/logger"
	"github.com/pdfmaster/pdfcore/internal/pdfops"
	"github.com/pdfmaster/pdfcore/internal/queue"
	"github.com/pdfmaster/pdfcore/internal/ratelimit"
	tpl "github.com/pdfmaster/pdfcore/internal/template"
)

type Server struct {
	cfg       *config.Config
	router    *gin.Engine
	templates *tpl.Engine
	html2pdf  *html2pdf.Engine
	fonts     *fonts.Manager
	genSvc    *generators.Service
	queue     *queue.Queue
	batchMgr  *batch.Manager
	limiter   *ratelimit.RateLimiter
	ops       *pdfops.Processor
}

func NewServer(cfg *config.Config) *Server {
	gin.SetMode(cfg.Server.Mode)
	gin.DefaultWriter = ioutil.Discard

	tplEng := tpl.NewEngine(cfg.Storage.TemplateDir)
	_ = tplEng.LoadDir(cfg.Storage.TemplateDir)

	h2p := html2pdf.NewEngine(cfg.HTML2PDF)
	fm := fonts.NewManager(cfg.Fonts)
	_ = fm.Load()

	q := queue.New(cfg.Queue)
	rl := ratelimit.New(cfg.RateLim)
	rl.StartCleanup()

	ops := pdfops.NewProcessor()

	s := &Server{
		cfg:       cfg,
		templates: tplEng,
		html2pdf:  h2p,
		fonts:     fm,
		genSvc:    generators.NewService(cfg, tplEng, h2p, fm),
		queue:     q,
		batchMgr:  batch.NewManager(q),
		limiter:   rl,
		ops:       ops,
	}
	s.router = gin.New()
	s.router.Use(gin.Recovery())
	s.registerRoutes()
	s.registerQueueHandlers()
	q.Start()

	logger.Info("API server initialized", map[string]interface{}{
		"port":       cfg.Server.Port,
		"templates":  len(tplEng.List()),
		"fonts":      len(fm.List()),
		"workers":    cfg.Queue.WorkerCount,
	})
	return s
}

func (s *Server) registerQueueHandlers() {
	s.queue.RegisterHandler(queue.TypeGenerate, func(ctx context.Context, t *queue.Task) (map[string]interface{}, error) {
		return s.handleGenerateTask(ctx, t)
	})
	s.queue.RegisterHandler(queue.TypeBatch, func(ctx context.Context, t *queue.Task) (map[string]interface{}, error) {
		return s.handleBatchTask(ctx, t)
	})
	s.queue.RegisterHandler(queue.TypeMerge, func(ctx context.Context, t *queue.Task) (map[string]interface{}, error) {
		return s.handleProcessTask(ctx, t, "merge")
	})
	s.queue.RegisterHandler(queue.TypeSplit, func(ctx context.Context, t *queue.Task) (map[string]interface{}, error) {
		return s.handleProcessTask(ctx, t, "split")
	})
	s.queue.RegisterHandler(queue.TypeCompress, func(ctx context.Context, t *queue.Task) (map[string]interface{}, error) {
		return s.handleProcessTask(ctx, t, "compress")
	})
	s.queue.RegisterHandler(queue.TypeEncrypt, func(ctx context.Context, t *queue.Task) (map[string]interface{}, error) {
		return s.handleProcessTask(ctx, t, "encrypt")
	})
	s.queue.RegisterHandler(queue.TypeDecrypt, func(ctx context.Context, t *queue.Task) (map[string]interface{}, error) {
		return s.handleProcessTask(ctx, t, "decrypt")
	})
	s.queue.RegisterHandler(queue.TypeOCR, func(ctx context.Context, t *queue.Task) (map[string]interface{}, error) {
		return s.handleProcessTask(ctx, t, "ocr")
	})
}

func (s *Server) registerRoutes() {
	api := s.router.Group("/api/v1")
	api.Use(s.middlewareAuth(), s.middlewareRateLimit(), s.middlewareAudit())

	api.GET("/health", s.handleHealth)

	tpl := api.Group("/templates")
	{
		tpl.GET("", s.handleListTemplates)
		tpl.GET("/builtin", s.handleListBuiltinTemplates)
		tpl.GET("/:id", s.handleGetTemplate)
		tpl.GET("/:id/schema", s.handleGetSchema)
		tpl.POST("/:id/render", s.handleRenderTemplate)
	}

	gen := api.Group("/generate")
	{
		gen.POST("", s.handleGenerate)
		gen.POST("/html", s.handleHTMLToPDF)
		gen.POST("/stream", s.handleStreamGenerate)
	}

	ops := api.Group("/pdf")
	{
		ops.POST("/merge", s.handleMerge)
		ops.POST("/split", s.handleSplit)
		ops.POST("/compress", s.handleCompress)
		ops.POST("/encrypt", s.handleEncrypt)
		ops.POST("/decrypt", s.handleDecrypt)
		ops.POST("/watermark", s.handleWatermark)
		ops.POST("/ocr", s.handleOCR)
		ops.POST("/sign", s.handleSign)
		ops.POST("/info", s.handleInfo)
		ops.POST("/extract", s.handleExtract)
	}

	b := api.Group("/batch")
	{
		b.POST("", s.handleBatchCreate)
		b.GET("/:id", s.handleBatchStatus)
		b.POST("/:id/retry", s.handleBatchRetry)
		b.POST("/:id/cancel", s.handleBatchCancel)
		b.GET("", s.handleBatchList)
	}

	q := api.Group("/tasks")
	{
		q.GET("", s.handleTaskList)
		q.GET("/:id", s.handleTaskStatus)
		q.POST("/:id/cancel", s.handleTaskCancel)
	}

	fonts := api.Group("/fonts")
	{
		fonts.GET("", s.handleListFonts)
	}
}

func (s *Server) middlewareAuth() gin.HandlerFunc {
	return func(c *gin.Context) {
		userID := c.GetHeader("X-User-ID")
		if userID == "" {
			userID = "anonymous"
		}
		c.Set("user_id", userID)
		ip := c.ClientIP()
		c.Set("user_ip", ip)
		c.Next()
	}
}

func (s *Server) middlewareRateLimit() gin.HandlerFunc {
	return func(c *gin.Context) {
		if !s.cfg.RateLim.Enabled {
			c.Next()
			return
		}
		userID, _ := c.Get("user_id")
		ip := c.ClientIP()
		if !s.limiter.Allow(ip, userID.(string)) {
			s.writeError(c, apperr.RateLimitExceeded("rate limit exceeded"))
			c.Abort()
			return
		}
		c.Next()
	}
}

func (s *Server) middlewareAudit() gin.HandlerFunc {
	return func(c *gin.Context) {
		start := time.Now()
		c.Next()
		userID, _ := c.Get("user_id")
		userIP, _ := c.Get("user_ip")
		uid := ""
		uip := ""
		if userID != nil {
			uid = userID.(string)
		}
		if userIP != nil {
			uip = userIP.(string)
		}
		logger.RecordAudit(logger.AuditEntry{
			UserID:     uid,
			UserIP:     uip,
			Action:     c.Request.Method + " " + c.FullPath(),
			Success:    c.Writer.Status() < 400,
			DurationMs: time.Since(start).Milliseconds(),
		})
	}
}

func (s *Server) Run() error {
	addr := fmt.Sprintf(":%d", s.cfg.Server.Port)
	srv := &http.Server{
		Addr:         addr,
		Handler:      s.router,
		ReadTimeout:  s.cfg.Server.ReadTimeout,
		WriteTimeout: s.cfg.Server.WriteTimeout,
	}
	logger.Info("server starting", map[string]interface{}{"addr": addr})
	return srv.ListenAndServe()
}

func (s *Server) writeError(c *gin.Context, err error) {
	ae, ok := err.(*apperr.AppError)
	if !ok {
		ae = apperr.Internal("internal error", err)
	}
	logger.Warn("api error", map[string]interface{}{
		"code":    ae.Code,
		"msg":     ae.Message,
		"detail":  ae.Detail,
		"path":    c.FullPath(),
	})
	c.JSON(ae.HTTPStatus(), gin.H{
		"code":    ae.Code,
		"message": ae.Message,
		"detail":  ae.Detail,
		"success": false,
	})
}

func (s *Server) writeJSON(c *gin.Context, data interface{}) {
	c.JSON(http.StatusOK, gin.H{
		"code":    0,
		"message": "ok",
		"success": true,
		"data":    data,
	})
}

func (s *Server) writePDF(c *gin.Context, data []byte, filename string) {
	c.Header("Content-Type", "application/pdf")
	c.Header("Content-Disposition", fmt.Sprintf("attachment; filename=\"%s\"", filename))
	c.Data(http.StatusOK, "application/pdf", data)
}

func (s *Server) readJSON(c *gin.Context, v interface{}) error {
	b, err := ioutil.ReadAll(c.Request.Body)
	if err != nil {
		return apperr.BadRequest("read body failed")
	}
	if len(b) == 0 {
		return nil
	}
	if err := json.Unmarshal(b, v); err != nil {
		return apperr.InvalidParamsDetail("invalid json", err.Error())
	}
	return nil
}

func (s *Server) handleHealth(c *gin.Context) {
	s.writeJSON(c, gin.H{
		"status":    "ok",
		"timestamp": time.Now().Unix(),
		"version":   "1.0.0",
	})
}

func (s *Server) handleListTemplates(c *gin.Context) {
	list := s.templates.List()
	out := make([]map[string]interface{}, len(list))
	for i, t := range list {
		out[i] = map[string]interface{}{
			"id":          t.ID,
			"name":        t.Name,
			"category":    t.Category,
			"description": t.Description,
			"engine":      t.EngineType,
		}
	}
	s.writeJSON(c, out)
}

func (s *Server) handleListBuiltinTemplates(c *gin.Context) {
	s.writeJSON(c, generators.ListBuiltinTemplates())
}

func (s *Server) handleGetTemplate(c *gin.Context) {
	id := c.Param("id")
	infoList := s.templates.List()
	for _, t := range infoList {
		if t.ID == id {
			s.writeJSON(c, map[string]interface{}{
				"id":          t.ID,
				"name":        t.Name,
				"description": t.Description,
				"layout":      t.Layout,
			})
			return
		}
	}
	s.writeError(c, apperr.TemplateNotFound(id))
}

func (s *Server) handleGetSchema(c *gin.Context) {
	id := c.Param("id")
	schema := s.templates.GetSchema(id)
	if schema == nil {
		s.writeJSON(c, nil)
		return
	}
	s.writeJSON(c, schema)
}

func (s *Server) handleRenderTemplate(c *gin.Context) {
	id := c.Param("id")
	var req struct {
		Data map[string]interface{} `json:"data"`
	}
	if err := s.readJSON(c, &req); err != nil {
		s.writeError(c, err)
		return
	}
	html, _, err := s.templates.Render(id, req.Data)
	if err != nil {
		s.writeError(c, err)
		return
	}
	s.writeJSON(c, gin.H{"html": html})
}

func (s *Server) handleGenerate(c *gin.Context) {
	var req generators.GenerateRequest
	if err := s.readJSON(c, &req); err != nil {
		s.writeError(c, err)
		return
	}
	async := c.Query("async") == "true"
	userID, _ := c.Get("user_id")
	userIP, _ := c.Get("user_ip")
	uid := ""
	uip := ""
	if userID != nil {
		uid = userID.(string)
	}
	if userIP != nil {
		uip = userIP.(string)
	}

	if async {
		payload := make(map[string]interface{})
		b, _ := json.Marshal(req)
		json.Unmarshal(b, &payload)
		taskID, err := s.queue.Submit(&queue.Task{
			Type:    queue.TypeGenerate,
			Payload: payload,
			UserID:  uid,
			UserIP:  uip,
		})
		if err != nil {
			s.writeError(c, err)
			return
		}
		s.writeJSON(c, gin.H{"task_id": taskID})
		return
	}

	ctx := c.Request.Context()
	result, err := s.genSvc.Generate(ctx, req, uid, uip)
	if err != nil {
		s.writeError(c, err)
		return
	}
	if c.Query("download") == "true" {
		s.writePDF(c, result.PDF, result.Filename)
		return
	}
	s.writeJSON(c, gin.H{
		"filename":   result.Filename,
		"size":       result.Size,
		"page_count": result.PageCount,
		"elapsed":    result.Elapsed.String(),
		"pdf":        fmt.Sprintf("data:application/pdf;base64,%s",
			encodeBase64(result.PDF)),
	})
}

func (s *Server) handleHTMLToPDF(c *gin.Context) {
	var req struct {
		HTML      string          `json:"html"`
		URL       string          `json:"url"`
		Options   html2pdf.Options `json:"options"`
		Async     bool            `json:"async"`
	}
	if err := s.readJSON(c, &req); err != nil {
		s.writeError(c, err)
		return
	}
	userID, _ := c.Get("user_id")
	uid := ""
	if userID != nil {
		uid = userID.(string)
	}
	ctx := c.Request.Context()
	opts := req.Options
	if opts.Backend == "" {
		opts.Backend = html2pdf.Backend(s.cfg.HTML2PDF.DefaultBackend)
	}
	var pdf []byte
	var err error
	if req.URL != "" {
		pdf, err = s.html2pdf.ConvertFile(ctx, req.URL, opts)
		if (err != nil || len(pdf) == 0) && req.URL != "" {
			html := fmt.Sprintf("<h1>%s</h1><p>%s</p>", req.URL, "(converted from URL - chrome/wkhtmltopdf unavailable)")
			gre := generators.GenerateRequest{Mode: generators.ModeHTMLRaw, HTML: html, HTMLOptions: opts}
			if r, gerr := s.genSvc.Generate(ctx, gre, uid, ""); gerr == nil && r != nil {
				pdf = r.PDF
				err = nil
			}
		}
	} else {
		if strings.TrimSpace(req.HTML) == "" {
			s.writeError(c, apperr.InvalidParams("html or url required"))
			return
		}
		gre := generators.GenerateRequest{Mode: generators.ModeHTMLRaw, HTML: req.HTML, HTMLOptions: opts}
		res, gerr := s.genSvc.Generate(ctx, gre, uid, "")
		if gerr != nil {
			err = gerr
		} else {
			pdf = res.PDF
		}
	}
	if err != nil {
		s.writeError(c, err)
		return
	}
	if c.Query("download") == "true" {
		s.writePDF(c, pdf, "html.pdf")
		return
	}
	s.writeJSON(c, gin.H{
		"size": len(pdf),
		"pdf":  fmt.Sprintf("data:application/pdf;base64,%s", encodeBase64(pdf)),
	})
}

func (s *Server) handleStreamGenerate(c *gin.Context) {
	var req struct {
		Elements []generators.StreamElement `json:"elements"`
		Header   string                    `json:"header"`
		Footer   string                    `json:"footer"`
		PageSize [2]float64                `json:"page_size"`
	}
	if err := s.readJSON(c, &req); err != nil {
		s.writeError(c, err)
		return
	}
	opt := elements.DefaultPageOption()
	if req.PageSize[0] > 0 {
		opt.PageWidthMM = req.PageSize
	}
	eng := layout.NewEngine(s.fonts, opt)
	if req.Header != "" {
		eng.SetHeader(func(p, t int) interface{} { return req.Header })
	}
	if req.Footer != "" {
		eng.SetFooter(func(p, t int) interface{} { return strings.ReplaceAll(req.Footer, "{page}", fmt.Sprintf("%d", p)) })
	}
	for _, el := range req.Elements {
		cfgJSON, _ := json.Marshal(el.Config)
		switch strings.ToLower(el.Type) {
		case "text":
			var t elements.TextElement
			json.Unmarshal(cfgJSON, &t)
			eng.AddText(t)
		case "table":
			var t elements.TableElement
			json.Unmarshal(cfgJSON, &t)
			eng.AddTable(t)
		case "image":
			var t elements.ImageElement
			json.Unmarshal(cfgJSON, &t)
			eng.AddImage(t)
		case "line":
			var t elements.LineElement
			json.Unmarshal(cfgJSON, &t)
			eng.AddLine(t)
		case "qrcode":
			var t elements.QRCodeElement
			json.Unmarshal(cfgJSON, &t)
			eng.AddQRCode(t)
		case "ln", "newline":
			h := 5.0
			if v, ok := el.Config["height"]; ok {
				if f, ok := v.(float64); ok {
					h = f
				}
			}
			eng.Ln(h)
		case "pagebreak":
			eng.AddPage()
		}
	}
	pdf, err := eng.Output()
	if err != nil {
		s.writeError(c, err)
		return
	}
	if c.Query("download") == "true" {
		s.writePDF(c, pdf, "stream.pdf")
		return
	}
	s.writeJSON(c, gin.H{
		"size":       len(pdf),
		"page_count": eng.PageCount(),
		"pdf":        fmt.Sprintf("data:application/pdf;base64,%s", encodeBase64(pdf)),
	})
}

func (s *Server) handleMerge(c *gin.Context) {
	var req struct {
		Inputs []string `json:"inputs"`
		Files  []string `json:"files"`
	}
	var jsonInputs [][]byte
	if c.ContentType() == "application/json" {
		if err := s.readJSON(c, &req); err == nil {
			sources := req.Inputs
			if len(sources) == 0 {
				sources = req.Files
			}
			for _, f := range sources {
				b, dErr := decodeBase64(f)
				if dErr == nil && len(b) > 0 {
					jsonInputs = append(jsonInputs, b)
				}
			}
		}
	} else if err := c.Request.ParseMultipartForm(500 << 20); err != nil {
		_ = s.readJSON(c, &req)
	}
	var inputs [][]byte
	form := c.Request.MultipartForm
	if form != nil {
		for _, fhs := range form.File {
			for _, fh := range fhs {
				f, err := fh.Open()
				if err != nil {
					continue
				}
				b, err := io.ReadAll(f)
				f.Close()
				if err == nil {
					inputs = append(inputs, b)
				}
			}
		}
	}
	if len(inputs) == 0 {
		inputs = jsonInputs
	}
	if len(inputs) < 2 {
		s.writeError(c, apperr.InvalidParams(fmt.Sprintf("need at least 2 pdfs, got %d", len(inputs))))
		return
	}
	merged, err := s.ops.Merge(inputs)
	if err != nil {
		s.writeError(c, err)
		return
	}
	if c.Query("download") == "true" {
		s.writePDF(c, merged, "merged.pdf")
		return
	}
	s.writeJSON(c, gin.H{
		"size": len(merged),
		"pdf":  fmt.Sprintf("data:application/pdf;base64,%s", encodeBase64(merged)),
	})
}

func (s *Server) handleSplit(c *gin.Context) {
	var opts pdfops.SplitOptions
	var pdf []byte
	if c.Request.MultipartForm != nil || c.Request.ContentLength > 0 {
		if err := c.Request.ParseMultipartForm(200 << 20); err == nil {
			form := c.Request.MultipartForm
			if form != nil {
				if v, ok := form.Value["mode"]; ok && len(v) > 0 {
					mode := strings.ToLower(v[0])
					switch mode {
					case "ranges":
						if pg, ok2 := form.Value["pages"]; ok2 && len(pg) > 0 {
							opts.PageRanges = parsePageRanges(pg[0])
						}
					case "chunk":
						if cs, ok2 := form.Value["chunk_size"]; ok2 && len(cs) > 0 {
							var n int
							fmt.Sscanf(cs[0], "%d", &n)
							opts.EveryNPages = n
						}
					case "single":
						opts.EveryNPages = 1
					case "range":
						var s, e int
						if sp, ok2 := form.Value["start_page"]; ok2 && len(sp) > 0 {
							fmt.Sscanf(sp[0], "%d", &s)
						}
						if ep, ok2 := form.Value["end_page"]; ok2 && len(ep) > 0 {
							fmt.Sscanf(ep[0], "%d", &e)
						}
						opts.StartPage = s
						opts.EndPage = e
					}
				}
				if v, ok := form.Value["pages"]; ok && len(v) > 0 && opts.PageRanges == nil {
					opts.PageRanges = parsePageRanges(v[0])
				}
				if v, ok := form.Value["chunk_size"]; ok && len(v) > 0 && opts.EveryNPages == 0 {
					var n int
					fmt.Sscanf(v[0], "%d", &n)
					opts.EveryNPages = n
				}
				for _, fhs := range form.File {
					for _, fh := range fhs {
						f, err := fh.Open()
						if err != nil {
							continue
						}
						b, err := io.ReadAll(f)
						f.Close()
						if err == nil {
							pdf = b
							break
						}
					}
					if len(pdf) > 0 {
						break
					}
				}
			}
		}
		if len(pdf) == 0 {
			var body struct {
				PDF   string              `json:"pdf"`
				Opts  pdfops.SplitOptions `json:"opts"`
			}
			if s.readJSON(c, &body) == nil {
				if body.PDF != "" {
					pdf, _ = decodeBase64(body.PDF)
				}
				opts = body.Opts
			}
		}
	}
	if len(pdf) == 0 {
		s.writeError(c, apperr.InvalidParams("no pdf provided"))
		return
	}
	parts, err := s.ops.Split(pdf, opts)
	if err != nil {
		s.writeError(c, err)
		return
	}
	out := make([]map[string]interface{}, len(parts))
	for i, p := range parts {
		out[i] = map[string]interface{}{
			"index": i,
			"size":  len(p),
			"pdf":   fmt.Sprintf("data:application/pdf;base64,%s", encodeBase64(p)),
		}
	}
	s.writeJSON(c, out)
}

func (s *Server) handleCompress(c *gin.Context) {
	pdf, opts := s.readPDFWithOptions(c, "compress")
	if len(pdf) == 0 {
		return
	}
	compressed, err := s.ops.Compress(pdf, 50)
	if err != nil {
		s.writeError(c, err)
		return
	}
	if c.Query("download") == "true" {
		s.writePDF(c, compressed, "compressed.pdf")
		return
	}
	s.writeJSON(c, gin.H{
		"original_size":   len(pdf),
		"compressed_size": len(compressed),
		"ratio":           fmt.Sprintf("%.2f%%", 100*float64(len(compressed))/float64(len(pdf))),
		"pdf":             fmt.Sprintf("data:application/pdf;base64,%s", encodeBase64(compressed)),
	})
	_ = opts
}

func (s *Server) handleEncrypt(c *gin.Context) {
	pdf, opts := s.readPDFWithOptions(c, "encrypt")
	if len(pdf) == 0 {
		return
	}
	var encOpts pdfops.EncryptionOptions
	if opts != nil {
		if b, err := json.Marshal(opts); err == nil {
			json.Unmarshal(b, &encOpts)
		}
	}
	if encOpts.KeyLength == 0 {
		encOpts.KeyLength = 256
	}
	if !encOpts.Permissions.AllowPrint {
		encOpts.Permissions.AllowPrint = true
		encOpts.Permissions.AllowCopy = true
		encOpts.Permissions.AllowEdit = true
		encOpts.Permissions.AllowAnnotate = true
	}
	encrypted, err := s.ops.Encrypt(pdf, encOpts)
	if err != nil {
		s.writeError(c, err)
		return
	}
	if c.Query("download") == "true" {
		s.writePDF(c, encrypted, "encrypted.pdf")
		return
	}
	s.writeJSON(c, gin.H{
		"size":      len(encrypted),
		"key_bits":  encOpts.KeyLength,
		"pdf":       fmt.Sprintf("data:application/pdf;base64,%s", encodeBase64(encrypted)),
	})
}

func (s *Server) handleDecrypt(c *gin.Context) {
	pdf, opts := s.readPDFWithOptions(c, "decrypt")
	if len(pdf) == 0 {
		return
	}
	password := ""
	if opts != nil {
		if p, ok := opts["password"].(string); ok {
			password = p
		}
	}
	decrypted, err := s.ops.Decrypt(pdf, password)
	if err != nil {
		s.writeError(c, err)
		return
	}
	if c.Query("download") == "true" {
		s.writePDF(c, decrypted, "decrypted.pdf")
		return
	}
	s.writeJSON(c, gin.H{
		"size": len(decrypted),
		"pdf":  fmt.Sprintf("data:application/pdf;base64,%s", encodeBase64(decrypted)),
	})
}

func (s *Server) handleWatermark(c *gin.Context) {
	pdf, opts := s.readPDFWithOptions(c, "watermark")
	if len(pdf) == 0 {
		return
	}
	var wmOpts pdfops.WatermarkOptions
	if opts != nil {
		if b, err := json.Marshal(opts); err == nil {
			json.Unmarshal(b, &wmOpts)
		}
	}
	if wmOpts.Text == "" && wmOpts.ImagePath == "" && len(wmOpts.ImageData) == 0 {
		wmOpts.Text = "CONFIDENTIAL"
	}
	if wmOpts.Opacity == 0 {
		wmOpts.Opacity = 0.3
	}
	watermarked, err := s.ops.Watermark(pdf, wmOpts)
	if err != nil {
		s.writeError(c, err)
		return
	}
	if c.Query("download") == "true" {
		s.writePDF(c, watermarked, "watermarked.pdf")
		return
	}
	s.writeJSON(c, gin.H{
		"size": len(watermarked),
		"pdf":  fmt.Sprintf("data:application/pdf;base64,%s", encodeBase64(watermarked)),
	})
}

func (s *Server) handleOCR(c *gin.Context) {
	pdf, opts := s.readPDFWithOptions(c, "ocr")
	if len(pdf) == 0 {
		return
	}
	lang := "eng+chi_sim"
	var pages []int
	if opts != nil {
		if l, ok := opts["lang"].(string); ok && l != "" {
			lang = l
		}
		if ps, ok := opts["pages"].([]interface{}); ok {
			pages = make([]int, 0, len(ps))
			for _, pi := range ps {
				if f, ok := pi.(float64); ok {
					pages = append(pages, int(f))
				}
			}
		}
	}
	async := c.Query("async") == "true"
	if async {
		userID, _ := c.Get("user_id")
		uid := ""
		if userID != nil {
			uid = userID.(string)
		}
		payload := map[string]interface{}{
			"pdf":   encodeBase64(pdf),
			"lang":  lang,
			"pages": pages,
		}
		taskID, err := s.queue.Submit(&queue.Task{
			Type:    queue.TypeOCR,
			Payload: payload,
			UserID:  uid,
		})
		if err != nil {
			s.writeError(c, err)
			return
		}
		s.writeJSON(c, gin.H{"task_id": taskID})
		return
	}
	ocrRes, err := s.ops.OCR(pdf, lang, pages)
	if err != nil {
		s.writeError(c, err)
		return
	}
	s.writeJSON(c, gin.H{
		"text_length": len(ocrRes.Text),
		"text":        ocrRes.Text,
		"lang":        ocrRes.Lang,
		"confidence":  ocrRes.Confidence,
	})
}

func (s *Server) handleSign(c *gin.Context) {
	pdf, opts := s.readPDFWithOptions(c, "sign")
	if len(pdf) == 0 {
		return
	}
	var signOpts pdfops.SignOptions
	if opts != nil {
		if b, err := json.Marshal(opts); err == nil {
			json.Unmarshal(b, &signOpts)
		}
	}
	if signOpts.Reason == "" {
		signOpts.Reason = "Document signed"
	}
	signed, err := s.ops.Sign(pdf, signOpts)
	if err != nil {
		s.writeError(c, err)
		return
	}
	if c.Query("download") == "true" {
		s.writePDF(c, signed, "signed.pdf")
		return
	}
	s.writeJSON(c, gin.H{
		"size": len(signed),
		"pdf":  fmt.Sprintf("data:application/pdf;base64,%s", encodeBase64(signed)),
	})
}

func (s *Server) handleInfo(c *gin.Context) {
	pdf, _ := s.readPDFWithOptions(c, "info")
	if len(pdf) == 0 {
		return
	}
	info, err := s.ops.GetInfo(pdf)
	if err != nil {
		s.writeError(c, err)
		return
	}
	s.writeJSON(c, info)
}

func (s *Server) handleExtract(c *gin.Context) {
	pdf, opts := s.readPDFWithOptions(c, "extract")
	if len(pdf) == 0 {
		return
	}
	mode := "text"
	if opts != nil {
		if m, ok := opts["mode"].(string); ok {
			mode = m
		}
	}
	switch mode {
	case "images":
		images, err := s.ops.GetImages(pdf)
		if err != nil {
			s.writeError(c, err)
			return
		}
		out := make([]map[string]interface{}, len(images))
		for i, img := range images {
			out[i] = map[string]interface{}{
				"index": i,
				"size":  len(img),
				"data":  fmt.Sprintf("data:image/png;base64,%s", encodeBase64(img)),
			}
		}
		s.writeJSON(c, gin.H{"mode": "images", "count": len(images), "images": out})
	case "attachments":
		atts, err := s.ops.ExtractAttachments(pdf)
		if err != nil {
			s.writeError(c, err)
			return
		}
		out := make([]map[string]interface{}, 0, len(atts))
		for name, data := range atts {
			out = append(out, map[string]interface{}{
				"name": name,
				"size": len(data),
				"data": encodeBase64(data),
			})
		}
		s.writeJSON(c, gin.H{"mode": "attachments", "count": len(atts), "attachments": out})
	default:
		text, err := s.ops.ExtractText(pdf, nil)
		if err != nil {
			s.writeError(c, err)
			return
		}
		s.writeJSON(c, gin.H{"mode": "text", "text_length": len(text), "text": text})
	}
}

func (s *Server) handleBatchCreate(c *gin.Context) {
	var req struct {
		TemplateID  string                   `json:"template_id"`
		Items       []map[string]interface{} `json:"items"`
		Concurrency int                      `json:"concurrency"`
		CallbackURL string                   `json:"callback_url"`
		Options     map[string]interface{}   `json:"options"`
	}
	if err := s.readJSON(c, &req); err != nil {
		s.writeError(c, err)
		return
	}
	userID, _ := c.Get("user_id")
	uid := ""
	if userID != nil {
		uid = userID.(string)
	}
	opts := batch.BatchOptions{
		Concurrency: req.Concurrency,
	}
	if req.Concurrency <= 0 {
		opts.Concurrency = 4
	}
	job, err := s.batchMgr.Create(req.TemplateID, req.Items, opts)
	if err != nil {
		s.writeError(c, err)
		return
	}
	tplID := req.TemplateID
	userIP, _ := c.Get("user_ip")
	uip := ""
	if userIP != nil {
		uip = userIP.(string)
	}
	go func() {
		genFn := func(data map[string]interface{}) ([]byte, error) {
			greq := generators.GenerateRequest{
				Mode:       generators.ModeHTMLTemplate,
				TemplateID: tplID,
				Data:       data,
			}
			ctx, cancel := context.WithTimeout(context.Background(), 120*time.Second)
			defer cancel()
			res, gerr := s.genSvc.Generate(ctx, greq, uid, uip)
			if gerr != nil {
				return nil, gerr
			}
			return res.PDF, nil
		}
		if rerr := s.batchMgr.Run(context.Background(), job.ID, genFn); rerr != nil {
			logger.Warn("batch run failed", map[string]interface{}{
				"job_id": job.ID,
				"err":    rerr.Error(),
			})
		}
	}()
	s.writeJSON(c, gin.H{
		"job_id":      job.ID,
		"total":       job.Total,
		"concurrency": job.Options.Concurrency,
		"status":      job.Status,
		"created_at":  job.StartTime.Format(time.RFC3339),
	})
}

func (s *Server) handleBatchStatus(c *gin.Context) {
	id := c.Param("id")
	_, ok := s.batchMgr.Get(id)
	if !ok {
		s.writeError(c, apperr.NotFound("batch job: "+id))
		return
	}
	progress, processed, succeeded, failed := s.batchMgr.GetProgress(id)
	s.writeJSON(c, gin.H{
		"job_id":    id,
		"progress":  progress,
		"processed": processed,
		"succeeded": succeeded,
		"failed":    failed,
	})
}

func (s *Server) handleBatchRetry(c *gin.Context) {
	id := c.Param("id")
	job, ok := s.batchMgr.Get(id)
	if !ok {
		s.writeError(c, apperr.NotFound("batch job: "+id))
		return
	}
	userID, _ := c.Get("user_id")
	uid := ""
	if userID != nil {
		uid = userID.(string)
	}
	userIP, _ := c.Get("user_ip")
	uip := ""
	if userIP != nil {
		uip = userIP.(string)
	}
	tplID := job.TemplateID
	genFn := func(data map[string]interface{}) ([]byte, error) {
		greq := generators.GenerateRequest{
			Mode:       generators.ModeHTMLTemplate,
			TemplateID: tplID,
			Data:       data,
		}
		ctx, cancel := context.WithTimeout(context.Background(), 120*time.Second)
		defer cancel()
		res, gerr := s.genSvc.Generate(ctx, greq, uid, uip)
		if gerr != nil {
			return nil, gerr
		}
		return res.PDF, nil
	}
	err := s.batchMgr.RetryFailed(c.Request.Context(), id, genFn)
	if err != nil {
		s.writeError(c, err)
		return
	}
	s.writeJSON(c, gin.H{"status": "retried", "job_id": id})
}

func (s *Server) handleBatchCancel(c *gin.Context) {
	id := c.Param("id")
	if ok := s.batchMgr.Cancel(id); !ok {
		s.writeError(c, apperr.NotFound("batch job: "+id))
		return
	}
	s.writeJSON(c, gin.H{"status": "cancelled"})
}

func (s *Server) handleBatchList(c *gin.Context) {
	userID, _ := c.Get("user_id")
	uid := ""
	if userID != nil {
		uid = userID.(string)
	}
	jobs := s.batchMgr.List(uid)
	out := make([]map[string]interface{}, len(jobs))
	for i, j := range jobs {
		progress, processed, succeeded, failed := s.batchMgr.GetProgress(j.ID)
		out[i] = map[string]interface{}{
			"job_id":    j.ID,
			"total":     j.Total,
			"processed": processed,
			"succeeded": succeeded,
			"failed":    failed,
			"status":    j.Status,
			"progress":  fmt.Sprintf("%.1f%%", progress),
			"created":   j.StartTime.Format(time.RFC3339),
		}
		_ = uid
	}
	s.writeJSON(c, out)
}

func (s *Server) handleTaskList(c *gin.Context) {
	userID, _ := c.Get("user_id")
	uid := ""
	if userID != nil {
		uid = userID.(string)
	}
	tasks := s.queue.List("", uid)
	out := make([]map[string]interface{}, len(tasks))
	for i, t := range tasks {
		updated := t.CreatedAt
		if t.CompletedAt != nil {
			updated = *t.CompletedAt
		} else if t.StartedAt != nil {
			updated = *t.StartedAt
		}
		out[i] = map[string]interface{}{
			"task_id":   t.ID,
			"type":      t.Type,
			"status":    t.Status,
			"progress":  t.Progress,
			"retry":     t.RetryCount,
			"created":   t.CreatedAt.Format(time.RFC3339),
			"updated":   updated.Format(time.RFC3339),
		}
	}
	s.writeJSON(c, out)
}

func (s *Server) handleTaskStatus(c *gin.Context) {
	id := c.Param("id")
	task, ok := s.queue.Get(id)
	if !ok || task == nil {
		s.writeError(c, apperr.NotFound("task: "+id))
		return
	}
	updated := task.CreatedAt
	if task.CompletedAt != nil {
		updated = *task.CompletedAt
	} else if task.StartedAt != nil {
		updated = *task.StartedAt
	}
	result := map[string]interface{}{
		"task_id":  task.ID,
		"type":     task.Type,
		"status":   task.Status,
		"progress": task.Progress,
		"retry":    task.RetryCount,
		"created":  task.CreatedAt.Format(time.RFC3339),
		"updated":  updated.Format(time.RFC3339),
	}
	if task.Error != "" {
		result["error"] = task.Error
	}
	if task.Result != nil {
		result["result"] = task.Result
	}
	s.writeJSON(c, result)
}

func (s *Server) handleTaskCancel(c *gin.Context) {
	id := c.Param("id")
	if ok := s.queue.Cancel(id); !ok {
		s.writeError(c, apperr.NotFound("task: "+id))
		return
	}
	s.writeJSON(c, gin.H{"status": "cancelled"})
}

func (s *Server) handleListFonts(c *gin.Context) {
	list := s.fonts.List()
	out := make([]map[string]interface{}, len(list))
	for i, f := range list {
		out[i] = map[string]interface{}{
			"family":   f.Family,
			"style":    f.Style,
			"file":     f.Path,
			"is_cjk":   f.IsCJK,
			"subset":   f.SubsetChars != "",
		}
	}
	s.writeJSON(c, out)
}

func (s *Server) readPDFWithOptions(c *gin.Context, key string) ([]byte, map[string]interface{}) {
	var pdf []byte
	var opts map[string]interface{}

	if c.Request.MultipartForm != nil || (c.Request.ContentLength > 0 && strings.HasPrefix(c.ContentType(), "multipart/")) {
		if err := c.Request.ParseMultipartForm(200 << 20); err == nil {
			form := c.Request.MultipartForm
			if form != nil {
				for k, vals := range form.Value {
					if k != "file" && k != "pdf" && len(vals) > 0 {
						if opts == nil {
							opts = make(map[string]interface{})
						}
						opts[k] = vals[0]
					}
				}
				for _, fhs := range form.File {
					for _, fh := range fhs {
						f, err := fh.Open()
						if err != nil {
							continue
						}
						b, err := io.ReadAll(f)
						f.Close()
						if err == nil {
							pdf = b
							break
						}
					}
					if len(pdf) > 0 {
						break
					}
				}
			}
		}
	}

	if len(pdf) == 0 {
		var body struct {
			PDF   string                 `json:"pdf"`
			Opts  map[string]interface{} `json:"opts"`
			File  string                 `json:"file"`
		}
		b, err := ioutil.ReadAll(c.Request.Body)
		if err == nil && len(b) > 0 {
			if err2 := json.Unmarshal(b, &body); err2 == nil {
				if body.PDF != "" {
					pdf, _ = decodeBase64(body.PDF)
				} else if body.File != "" {
					pdf, _ = decodeBase64(body.File)
				}
				if body.Opts != nil {
					opts = body.Opts
				}
			} else {
				body2 := make(map[string]interface{})
				if json.Unmarshal(b, &body2) == nil {
					if v, ok := body2["pdf"].(string); ok && v != "" {
						pdf, _ = decodeBase64(v)
					} else if v, ok := body2["file"].(string); ok && v != "" {
						pdf, _ = decodeBase64(v)
					}
					if v, ok := body2["opts"].(map[string]interface{}); ok {
						opts = v
					} else if v, ok := body2["options"].(map[string]interface{}); ok {
						opts = v
					}
				}
			}
		}
	}

	if len(pdf) == 0 && key != "info" {
		s.writeError(c, apperr.InvalidParams("no pdf provided"))
		return nil, opts
	}
	return pdf, opts
}

func (s *Server) handleGenerateTask(ctx context.Context, t *queue.Task) (map[string]interface{}, error) {
	var req generators.GenerateRequest
	b, _ := json.Marshal(t.Payload)
	if err := json.Unmarshal(b, &req); err != nil {
		return nil, apperr.InvalidParamsDetail("invalid payload", err.Error())
	}
	result, err := s.genSvc.Generate(ctx, req, t.UserID, t.UserIP)
	if err != nil {
		return nil, err
	}
	return map[string]interface{}{
		"filename":   result.Filename,
		"size":       result.Size,
		"page_count": result.PageCount,
		"elapsed":    result.Elapsed.String(),
		"pdf":        encodeBase64(result.PDF),
	}, nil
}

func (s *Server) handleBatchTask(ctx context.Context, t *queue.Task) (map[string]interface{}, error) {
	jobID, _ := t.Payload["job_id"].(string)
	if jobID == "" {
		return nil, apperr.InvalidParams("missing job_id")
	}
	genFn := func(data map[string]interface{}) ([]byte, error) {
		req := generators.GenerateRequest{
			TemplateID: "",
			Data:       data,
			Mode:       generators.ModeStream,
		}
		res, gerr := s.genSvc.Generate(ctx, req, t.UserID, t.UserIP)
		if gerr != nil {
			return nil, gerr
		}
		return res.PDF, nil
	}
	runErr := s.batchMgr.Run(ctx, jobID, genFn)
	if runErr != nil {
		return nil, runErr
	}
	s.queue.UpdateProgress(t.ID, 100.0, "batch complete")
	progress, processed, succeeded, failed := s.batchMgr.GetProgress(jobID)
	return map[string]interface{}{
		"job_id":    jobID,
		"total":     processed + succeeded + failed,
		"processed": processed,
		"succeeded": succeeded,
		"failed":    failed,
		"progress":  progress,
	}, nil
}

func (s *Server) handleProcessTask(ctx context.Context, t *queue.Task, op string) (map[string]interface{}, error) {
	pdfB64, _ := t.Payload["pdf"].(string)
	pdf, err := decodeBase64(pdfB64)
	if err != nil || len(pdf) == 0 {
		return nil, apperr.InvalidParams("missing or invalid pdf")
	}
	switch op {
	case "merge":
		var pdfs [][]byte
		if arr, ok := t.Payload["pdfs"].([]interface{}); ok {
			for _, item := range arr {
				if s, ok := item.(string); ok {
					if b, err := decodeBase64(s); err == nil && len(b) > 0 {
						pdfs = append(pdfs, b)
					}
				}
			}
		}
		if len(pdfs) < 2 {
			return nil, apperr.InvalidParams("need at least 2 pdfs")
		}
		merged, err := s.ops.Merge(pdfs)
		if err != nil {
			return nil, err
		}
		return map[string]interface{}{"size": len(merged), "pdf": encodeBase64(merged)}, nil
	case "split":
		var opts pdfops.SplitOptions
		if raw, ok := t.Payload["opts"]; ok {
			b, _ := json.Marshal(raw)
			json.Unmarshal(b, &opts)
		}
		parts, err := s.ops.Split(pdf, opts)
		if err != nil {
			return nil, err
		}
		out := make([]map[string]interface{}, len(parts))
		for i, p := range parts {
			out[i] = map[string]interface{}{"index": i, "size": len(p), "pdf": encodeBase64(p)}
		}
		return map[string]interface{}{"parts": out}, nil
	case "compress":
		c, err := s.ops.Compress(pdf, 50)
		if err != nil {
			return nil, err
		}
		return map[string]interface{}{
			"original_size":   len(pdf),
			"compressed_size": len(c),
			"pdf":             encodeBase64(c),
		}, nil
	case "encrypt":
		var opts pdfops.EncryptionOptions
		if raw, ok := t.Payload["opts"]; ok {
			b, _ := json.Marshal(raw)
			json.Unmarshal(b, &opts)
		}
		if opts.KeyLength == 0 {
			opts.KeyLength = 256
		}
		e, err := s.ops.Encrypt(pdf, opts)
		if err != nil {
			return nil, err
		}
		return map[string]interface{}{"size": len(e), "key_bits": opts.KeyLength, "pdf": encodeBase64(e)}, nil
	case "decrypt":
		password, _ := t.Payload["password"].(string)
		d, err := s.ops.Decrypt(pdf, password)
		if err != nil {
			return nil, err
		}
		return map[string]interface{}{"size": len(d), "pdf": encodeBase64(d)}, nil
	case "ocr":
		lang := "eng+chi_sim"
		var pages []int
		if l, ok := t.Payload["lang"].(string); ok && l != "" {
			lang = l
		}
		if ps, ok := t.Payload["pages"].([]interface{}); ok {
			pages = make([]int, 0, len(ps))
			for _, pi := range ps {
				if f, ok := pi.(float64); ok {
					pages = append(pages, int(f))
				}
			}
		}
		ocrRes, err := s.ops.OCR(pdf, lang, pages)
		if err != nil {
			return nil, err
		}
		return map[string]interface{}{
			"text":       ocrRes.Text,
			"lang":       ocrRes.Lang,
			"length":     len(ocrRes.Text),
			"confidence": ocrRes.Confidence,
		}, nil
	}
	return nil, apperr.Internal("unknown op: "+op, nil)
}

func encodeBase64(b []byte) string {
	return base64.StdEncoding.EncodeToString(b)
}

func decodeBase64(s string) ([]byte, error) {
	return base64.StdEncoding.DecodeString(s)
}

func parsePageRanges(s string) [][2]int {
	ranges := make([][2]int, 0)
	parts := strings.Split(s, ",")
	for _, p := range parts {
		p = strings.TrimSpace(p)
		if p == "" {
			continue
		}
		if strings.Contains(p, "-") {
			segs := strings.SplitN(p, "-", 2)
			var start, end int
			fmt.Sscanf(strings.TrimSpace(segs[0]), "%d", &start)
			fmt.Sscanf(strings.TrimSpace(segs[1]), "%d", &end)
			if start > end {
				start, end = end, start
			}
			ranges = append(ranges, [2]int{start, end})
		} else {
			var n int
			fmt.Sscanf(p, "%d", &n)
			ranges = append(ranges, [2]int{n, n})
		}
	}
	return ranges
}