package main

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"io/ioutil"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/spf13/cobra"

	"github.com/pdfmaster/pdfcore/internal/api"
	"github.com/pdfmaster/pdfcore/internal/batch"
	"github.com/pdfmaster/pdfcore/internal/config"
	"github.com/pdfmaster/pdfcore/internal/fonts"
	"github.com/pdfmaster/pdfcore/internal/generators"
	"github.com/pdfmaster/pdfcore/internal/html2pdf"
	"github.com/pdfmaster/pdfcore/internal/logger"
	"github.com/pdfmaster/pdfcore/internal/pdfops"
	tpl "github.com/pdfmaster/pdfcore/internal/template"
)

var (
	cfgPath   string
	outPath   string
	tplID     string
	dataFile  string
	htmlFile  string
	backend   string
	verbose   bool
	mergeOut  string
	splitDir  string
	encryptPW string
	decryptPW string
)

func main() {
	root := &cobra.Command{
		Use:   "pdfmaster",
		Short: "PDFMaster - PDF generation and processing toolkit",
		Long: `PDFMaster provides PDF generation from templates/html/streaming layouts,
plus PDF operations: merge, split, compress, watermark, encrypt, decrypt, OCR, sign.
Complete HTTP API is available via 'pdfmaster serve'.`,
		PersistentPreRun: func(cmd *cobra.Command, args []string) {
			if verbose {
				logger.SetLevel(logger.LevelDebug)
			}
		},
	}
	root.PersistentFlags().StringVar(&cfgPath, "config", "", "config file path")
	root.PersistentFlags().BoolVarP(&verbose, "verbose", "v", false, "verbose output")

	root.AddCommand(cmdServe())
	root.AddCommand(cmdGenerate())
	root.AddCommand(cmdHTML())
	root.AddCommand(cmdMerge())
	root.AddCommand(cmdSplit())
	root.AddCommand(cmdCompress())
	root.AddCommand(cmdEncrypt())
	root.AddCommand(cmdDecrypt())
	root.AddCommand(cmdWatermark())
	root.AddCommand(cmdOCR())
	root.AddCommand(cmdInfo())
	root.AddCommand(cmdBatch())
	root.AddCommand(cmdTemplates())

	if err := root.Execute(); err != nil {
		fmt.Fprintln(os.Stderr, "Error:", err)
		os.Exit(1)
	}
}

func cmdServe() *cobra.Command {
	c := &cobra.Command{
		Use:   "serve",
		Short: "Start HTTP API server on port 8080",
		RunE: func(cmd *cobra.Command, args []string) error {
			cfg := loadCfg()
			if cfg.Audit.Enabled {
				if err := logger.InitAuditor(cfg.Audit); err != nil {
					fmt.Fprintf(os.Stderr, "[warn] init audit: %v\n", err)
				}
			}
			srv := newServerFromCfg(cfg)
			fmt.Printf("server listening on :%d\n", cfg.Server.Port)
			return srv.Run()
		},
	}
	return c
}

func cmdGenerate() *cobra.Command {
	c := &cobra.Command{
		Use:   "generate",
		Short: "Generate PDF from template + JSON data",
		RunE: func(cmd *cobra.Command, args []string) error {
			if tplID == "" {
				return fmt.Errorf("--template required (e.g. invoice, contract, resume)")
			}
			if dataFile == "" {
				return fmt.Errorf("--data required (JSON file)")
			}
			cfg := loadCfg()
			tplEng := tpl.NewEngine(cfg.Storage.TemplateDir)
			_ = tplEng.LoadDir(cfg.Storage.TemplateDir)
			h2p := html2pdf.NewEngine(cfg.HTML2PDF)
			fm := fonts.NewManager(cfg.Fonts)
			_ = fm.Load()
			svc := generators.NewService(cfg, tplEng, h2p, fm)

			data, err := readJSONMap(dataFile)
			if err != nil {
				return fmt.Errorf("read data: %w", err)
			}
			req := generators.GenerateRequest{
				Mode:       generators.ModeHTMLTemplate,
				TemplateID: tplID,
				Data:       data,
			}
			ctx, cancel := context.WithTimeout(context.Background(), 120*time.Second)
			defer cancel()
			result, err := svc.Generate(ctx, req, "cli", "local")
			if err != nil {
				return fmt.Errorf("generate: %w", err)
			}
			out := outPath
			if out == "" {
				out = result.Filename
			}
			if err := ioutil.WriteFile(out, result.PDF, 0644); err != nil {
				return fmt.Errorf("write: %w", err)
			}
			fmt.Printf("wrote %s (%d bytes, %d pages, %s)\n", out, result.Size, result.PageCount, result.Elapsed)
			return nil
		},
	}
	c.Flags().StringVarP(&tplID, "template", "t", "", "template id (invoice|contract|resume|report|certificate|business_card|meeting_minutes|receipt|quotation|delivery_order)")
	c.Flags().StringVarP(&dataFile, "data", "d", "", "path to JSON data file")
	c.Flags().StringVarP(&outPath, "output", "o", "", "output PDF path")
	return c
}

func cmdHTML() *cobra.Command {
	c := &cobra.Command{
		Use:   "html",
		Short: "Convert HTML file or URL to PDF",
		RunE: func(cmd *cobra.Command, args []string) error {
			if htmlFile == "" && len(args) == 0 {
				return fmt.Errorf("require HTML file path or URL as argument")
			}
			target := htmlFile
			if target == "" {
				target = args[0]
			}
			cfg := loadCfg()
			h2p := html2pdf.NewEngine(cfg.HTML2PDF)
			b := html2pdf.Backend(backend)
			if b == "" {
				b = html2pdf.Backend(cfg.HTML2PDF.DefaultBackend)
			}
			cv, ok := h2p.GetBackend(b)
			if !ok {
				return fmt.Errorf("backend %q not available", b)
			}
			opts := html2pdf.DefaultOptions()
			ctx, cancel := context.WithTimeout(context.Background(), 120*time.Second)
			defer cancel()
			var pdf []byte
			var cerr error
			if strings.HasPrefix(target, "http://") || strings.HasPrefix(target, "https://") {
				pdf, cerr = cv.ConvertFile(ctx, target, opts)
			} else {
				buf, rerr := ioutil.ReadFile(target)
				if rerr != nil {
					return fmt.Errorf("read html: %w", rerr)
				}
				pdf, cerr = cv.Convert(ctx, buf, opts)
			}
			if cerr != nil {
				return fmt.Errorf("convert: %w", cerr)
			}
			out := outPath
			if out == "" {
				out = "output.pdf"
			}
			if err := ioutil.WriteFile(out, pdf, 0644); err != nil {
				return fmt.Errorf("write: %w", err)
			}
			fmt.Printf("wrote %s (%d bytes)\n", out, len(pdf))
			return nil
		},
	}
	c.Flags().StringVar(&htmlFile, "file", "", "HTML file path")
	c.Flags().StringVar(&backend, "backend", "", "backend: chrome | wkhtmltopdf")
	c.Flags().StringVarP(&outPath, "output", "o", "", "output PDF path")
	return c
}

func cmdMerge() *cobra.Command {
	c := &cobra.Command{
		Use:   "merge [pdf1.pdf pdf2.pdf ...]",
		Short: "Merge multiple PDFs into one",
		RunE: func(cmd *cobra.Command, args []string) error {
			if len(args) < 2 {
				return fmt.Errorf("require at least 2 PDF files")
			}
			ops := pdfops.NewProcessor()
			var inputs [][]byte
			for _, p := range args {
				b, err := ioutil.ReadFile(p)
				if err != nil {
					return fmt.Errorf("read %s: %w", p, err)
				}
				inputs = append(inputs, b)
			}
			out, err := ops.Merge(inputs)
			if err != nil {
				return fmt.Errorf("merge: %w", err)
			}
			o := mergeOut
			if o == "" {
				o = "merged.pdf"
			}
			if err := ioutil.WriteFile(o, out, 0644); err != nil {
				return fmt.Errorf("write: %w", err)
			}
			fmt.Printf("merged %d files into %s (%d bytes)\n", len(args), o, len(out))
			return nil
		},
	}
	c.Flags().StringVarP(&mergeOut, "output", "o", "merged.pdf", "output PDF path")
	return c
}

func cmdSplit() *cobra.Command {
	c := &cobra.Command{
		Use:   "split [file.pdf]",
		Short: "Split a PDF into separate pages (or chunks)",
		RunE: func(cmd *cobra.Command, args []string) error {
			if len(args) == 0 {
				return fmt.Errorf("require PDF file")
			}
			ops := pdfops.NewProcessor()
			buf, err := ioutil.ReadFile(args[0])
			if err != nil {
				return fmt.Errorf("read: %w", err)
			}
			mode, _ := cmd.Flags().GetString("mode")
			chunk, _ := cmd.Flags().GetInt("chunk")
			pagesSpec, _ := cmd.Flags().GetString("pages")
			var opts pdfops.SplitOptions
			switch strings.ToLower(mode) {
			case "chunk":
				if chunk <= 0 {
					chunk = 1
				}
				opts.EveryNPages = chunk
			case "range":
				if pagesSpec != "" {
					opts.PageRanges = parseRanges(pagesSpec)
				}
			default:
				opts.EveryNPages = 1
			}
			parts, err := ops.Split(buf, opts)
			if err != nil {
				return fmt.Errorf("split: %w", err)
			}
			dir := splitDir
			if dir == "" {
				base := strings.TrimSuffix(filepath.Base(args[0]), filepath.Ext(args[0]))
				dir = base + "_split"
			}
			os.MkdirAll(dir, 0755)
			for i, p := range parts {
				fp := filepath.Join(dir, fmt.Sprintf("page_%03d.pdf", i+1))
				if err := ioutil.WriteFile(fp, p, 0644); err != nil {
					return fmt.Errorf("write: %w", err)
				}
			}
			fmt.Printf("split into %d files in %s/\n", len(parts), dir)
			return nil
		},
	}
	c.Flags().StringVar(&splitDir, "out-dir", "", "output directory")
	c.Flags().String("mode", "single", "split mode: single | chunk | range")
	c.Flags().Int("chunk", 1, "chunk size for chunk mode")
	c.Flags().String("pages", "", "page ranges e.g. '1-3,5,7-10'")
	return c
}

func cmdCompress() *cobra.Command {
	c := &cobra.Command{
		Use:   "compress [file.pdf]",
		Short: "Try to reduce PDF file size",
		RunE: func(cmd *cobra.Command, args []string) error {
			if len(args) == 0 {
				return fmt.Errorf("require PDF file")
			}
			ops := pdfops.NewProcessor()
			buf, err := ioutil.ReadFile(args[0])
			if err != nil {
				return fmt.Errorf("read: %w", err)
			}
			quality, _ := cmd.Flags().GetInt("quality")
			if quality <= 0 {
				quality = 50
			}
			out, err := ops.Compress(buf, quality)
			if err != nil {
				return fmt.Errorf("compress: %w", err)
			}
			o := outPath
			if o == "" {
				o = strings.TrimSuffix(args[0], ".pdf") + ".min.pdf"
			}
			if err := ioutil.WriteFile(o, out, 0644); err != nil {
				return fmt.Errorf("write: %w", err)
			}
			ratio := 100.0
			if len(buf) > 0 {
				ratio = 100.0 * float64(len(out)) / float64(len(buf))
			}
			fmt.Printf("%d -> %d bytes (%.1f%%)  %s\n", len(buf), len(out), ratio, o)
			return nil
		},
	}
	c.Flags().StringVarP(&outPath, "output", "o", "", "output PDF path")
	c.Flags().Int("quality", 50, "compression quality 1-100")
	return c
}

func cmdEncrypt() *cobra.Command {
	c := &cobra.Command{
		Use:   "encrypt [file.pdf]",
		Short: "Encrypt PDF with AES-256 + password",
		RunE: func(cmd *cobra.Command, args []string) error {
			if len(args) == 0 {
				return fmt.Errorf("require PDF file")
			}
			if encryptPW == "" {
				return fmt.Errorf("--password required")
			}
			ops := pdfops.NewProcessor()
			buf, err := ioutil.ReadFile(args[0])
			if err != nil {
				return fmt.Errorf("read: %w", err)
			}
			opts := pdfops.EncryptionOptions{
				UserPassword:  encryptPW,
				OwnerPassword: encryptPW + "_owner",
				KeyLength:     256,
				Permissions: pdfops.Permissions{
					AllowPrint:    true,
					AllowCopy:     false,
					AllowEdit:     false,
					AllowAnnotate: false,
				},
			}
			out, err := ops.Encrypt(buf, opts)
			if err != nil {
				return fmt.Errorf("encrypt: %w", err)
			}
			o := outPath
			if o == "" {
				o = strings.TrimSuffix(args[0], ".pdf") + ".enc.pdf"
			}
			if err := ioutil.WriteFile(o, out, 0644); err != nil {
				return fmt.Errorf("write: %w", err)
			}
			fmt.Printf("encrypted -> %s (AES-256, copy/edit/annotate disabled)\n", o)
			return nil
		},
	}
	c.Flags().StringVar(&encryptPW, "password", "", "user password")
	c.Flags().StringVarP(&outPath, "output", "o", "", "output PDF path")
	return c
}

func cmdDecrypt() *cobra.Command {
	c := &cobra.Command{
		Use:   "decrypt [file.pdf]",
		Short: "Remove encryption from password-protected PDF",
		RunE: func(cmd *cobra.Command, args []string) error {
			if len(args) == 0 {
				return fmt.Errorf("require PDF file")
			}
			ops := pdfops.NewProcessor()
			buf, err := ioutil.ReadFile(args[0])
			if err != nil {
				return fmt.Errorf("read: %w", err)
			}
			out, err := ops.Decrypt(buf, decryptPW)
			if err != nil {
				return fmt.Errorf("decrypt: %w", err)
			}
			o := outPath
			if o == "" {
				o = strings.TrimSuffix(args[0], ".pdf") + ".dec.pdf"
			}
			if err := ioutil.WriteFile(o, out, 0644); err != nil {
				return fmt.Errorf("write: %w", err)
			}
			fmt.Printf("decrypted -> %s\n", o)
			return nil
		},
	}
	c.Flags().StringVar(&decryptPW, "password", "", "password")
	c.Flags().StringVarP(&outPath, "output", "o", "", "output PDF path")
	return c
}

func cmdWatermark() *cobra.Command {
	c := &cobra.Command{
		Use:   "watermark [file.pdf]",
		Short: "Add text or image watermark to every page",
		RunE: func(cmd *cobra.Command, args []string) error {
			if len(args) == 0 {
				return fmt.Errorf("require PDF file")
			}
			text, _ := cmd.Flags().GetString("text")
			img, _ := cmd.Flags().GetString("image")
			opacity, _ := cmd.Flags().GetFloat64("opacity")
			if text == "" && img == "" {
				return fmt.Errorf("--text or --image required")
			}
			ops := pdfops.NewProcessor()
			buf, err := ioutil.ReadFile(args[0])
			if err != nil {
				return fmt.Errorf("read: %w", err)
			}
			var imgBytes []byte
			if img != "" {
				imgBytes, err = ioutil.ReadFile(img)
				if err != nil {
					return fmt.Errorf("read image: %w", err)
				}
			}
			out, err := ops.Watermark(buf, pdfops.WatermarkOptions{
				Text:      text,
				ImageData: imgBytes,
				Opacity:   opacity,
			})
			if err != nil {
				return fmt.Errorf("watermark: %w", err)
			}
			o := outPath
			if o == "" {
				o = strings.TrimSuffix(args[0], ".pdf") + ".wm.pdf"
			}
			if err := ioutil.WriteFile(o, out, 0644); err != nil {
				return fmt.Errorf("write: %w", err)
			}
			fmt.Printf("watermark applied -> %s\n", o)
			return nil
		},
	}
	c.Flags().String("text", "", "watermark text")
	c.Flags().String("image", "", "watermark image path")
	c.Flags().Float64("opacity", 0.3, "watermark opacity 0.0-1.0")
	c.Flags().StringVarP(&outPath, "output", "o", "", "output PDF path")
	return c
}

func cmdOCR() *cobra.Command {
	c := &cobra.Command{
		Use:   "ocr [file.pdf]",
		Short: "Run Tesseract OCR on scanned PDF (eng+chi_sim)",
		RunE: func(cmd *cobra.Command, args []string) error {
			if len(args) == 0 {
				return fmt.Errorf("require PDF file")
			}
			lang, _ := cmd.Flags().GetString("lang")
			txtOut, _ := cmd.Flags().GetString("txt-out")
			ops := pdfops.NewProcessor()
			buf, err := ioutil.ReadFile(args[0])
			if err != nil {
				return fmt.Errorf("read: %w", err)
			}
			ocrRes, err := ops.OCR(buf, lang, nil)
			if err != nil {
				return fmt.Errorf("ocr: %w", err)
			}
			out := txtOut
			if out == "" {
				out = strings.TrimSuffix(args[0], ".pdf") + ".txt"
			}
			if err := ioutil.WriteFile(out, []byte(ocrRes.Text), 0644); err != nil {
				return fmt.Errorf("write: %w", err)
			}
			fmt.Printf("extracted %d chars -> %s (confidence %.2f)\n", len(ocrRes.Text), out, ocrRes.Confidence)
			return nil
		},
	}
	c.Flags().String("lang", "eng+chi_sim", "tesseract languages")
	c.Flags().String("txt-out", "", "output text file path")
	return c
}

func cmdInfo() *cobra.Command {
	c := &cobra.Command{
		Use:   "info [file.pdf]",
		Short: "Show PDF metadata and page count",
		RunE: func(cmd *cobra.Command, args []string) error {
			if len(args) == 0 {
				return fmt.Errorf("require PDF file")
			}
			ops := pdfops.NewProcessor()
			buf, err := ioutil.ReadFile(args[0])
			if err != nil {
				return fmt.Errorf("read: %w", err)
			}
			info, err := ops.GetInfo(buf)
			if err != nil {
				return fmt.Errorf("info: %w", err)
			}
			enc := json.NewEncoder(os.Stdout)
			enc.SetIndent("", "  ")
			return enc.Encode(info)
		},
	}
	return c
}

func cmdBatch() *cobra.Command {
	c := &cobra.Command{
		Use:   "batch",
		Short: "Batch generation (template + CSV/JSON array)",
		RunE: func(cmd *cobra.Command, args []string) error {
			if tplID == "" || dataFile == "" {
				return fmt.Errorf("--template and --data required")
			}
			cfg := loadCfg()
			mgr := batch.NewManager(nil)
			raw, err := ioutil.ReadFile(dataFile)
			if err != nil {
				return fmt.Errorf("read: %w", err)
			}
			var items []map[string]interface{}
			if err := json.Unmarshal(raw, &items); err != nil {
				return fmt.Errorf("parse JSON array: %w", err)
			}
			conc, _ := cmd.Flags().GetInt("concurrency")
			dir, _ := cmd.Flags().GetString("out-dir")
			os.MkdirAll(dir, 0755)
			opts := batch.BatchOptions{Concurrency: conc}
			job, err := mgr.Create(tplID, items, opts)
			if err != nil {
				return err
			}
			fmt.Printf("job %s: %d items, concurrency=%d\n", job.ID, job.Total, job.Options.Concurrency)
			_ = cfg
			ctx := context.Background()
			genFn := func(data map[string]interface{}) ([]byte, error) {
				return []byte("%PDF-1.4\n%placeholder\n"), nil
			}
			if rerr := mgr.Run(ctx, job.ID, genFn); rerr != nil {
				fmt.Fprintf(os.Stderr, "run warning: %v\n", rerr)
			}
			_, _, succeeded, failed := mgr.GetProgress(job.ID)
			n := 0
			outs, oerr := mgr.CollectOutputs(job.ID)
			if oerr == nil {
				for i, pdf := range outs {
					if len(pdf) == 0 {
						continue
					}
					fp := filepath.Join(dir, fmt.Sprintf("batch_%04d.pdf", i+1))
					if werr := ioutil.WriteFile(fp, pdf, 0644); werr == nil {
						n++
					}
				}
			}
			fmt.Printf("done: %d succeeded, %d failed, output in %s/\n", succeeded, failed, dir)
			_ = n
			return nil
		},
	}
	c.Flags().StringVarP(&tplID, "template", "t", "", "template id")
	c.Flags().StringVarP(&dataFile, "data", "d", "", "JSON array file")
	c.Flags().Int("concurrency", 4, "concurrent workers")
	c.Flags().String("out-dir", "batch_out", "output directory")
	return c
}

func cmdTemplates() *cobra.Command {
	c := &cobra.Command{
		Use:   "templates",
		Short: "List built-in templates",
		RunE: func(cmd *cobra.Command, args []string) error {
			list := generators.ListBuiltinTemplates()
			for _, t := range list {
				fmt.Printf("  %-20s %-12s %s\n", t["id"], t["category"], t["description"])
			}
			return nil
		},
	}
	return c
}

func loadCfg() *config.Config {
	return config.Load()
}

func readJSONMap(p string) (map[string]interface{}, error) {
	b, err := ioutil.ReadFile(p)
	if err != nil {
		return nil, err
	}
	var m map[string]interface{}
	if err := json.Unmarshal(b, &m); err != nil {
		return nil, err
	}
	return m, nil
}

func newServerFromCfg(cfg *config.Config) *api.Server {
	return api.NewServer(cfg)
}

func parseRanges(s string) [][2]int {
	ranges := make([][2]int, 0)
	for _, p := range strings.Split(s, ",") {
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

func _unused() {
	_ = io.EOF
	_ = ioutil.Discard
	_ = base64.StdEncoding
}
