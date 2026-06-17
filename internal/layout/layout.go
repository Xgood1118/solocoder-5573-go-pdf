package layout

import (
	"bytes"
	"fmt"
	"image/color"
	"io/ioutil"
	"math"
	"strings"
	"sync"

	"github.com/phpdave11/gofpdf"
	apperr "github.com/pdfmaster/pdfcore/internal/errors"
	"github.com/pdfmaster/pdfcore/internal/elements"
	"github.com/pdfmaster/pdfcore/internal/fonts"
	"github.com/pdfmaster/pdfcore/internal/utils"
)

type Engine struct {
	pdf         *gofpdf.Fpdf
	fonts       *fonts.Manager
	pageOpt     elements.PageOption
	currentY    float64
	headerFn    elements.HeaderFooterFn
	footerFn    elements.HeaderFooterFn
	watermark   *elements.Watermark
	totalPages  int
	fontCache   map[string]string
	usedFonts   map[string]*fonts.FontInfo
	pageStartY  float64
	contentW    float64
	contentH    float64
	bookmarks   []elements.BookmarkElement
	annotations []elements.AnnotationElement
	attachments []elements.AttachmentElement
	mu          sync.Mutex
	registeredCJK map[string]bool
	defaultFont string
}

func NewEngine(fm *fonts.Manager, opt elements.PageOption) *Engine {
	if opt.PageWidthMM[0] == 0 {
		opt = elements.DefaultPageOption()
	}
	e := &Engine{
		fonts:       fm,
		pageOpt:     opt,
		fontCache:   make(map[string]string),
		usedFonts:   make(map[string]*fonts.FontInfo),
		registeredCJK: make(map[string]bool),
	}
	e.initPdf()
	return e
}

func (e *Engine) initPdf() {
	orient := "P"
	if e.pageOpt.Orientation == "landscape" {
		orient = "L"
	}
	e.pdf = gofpdf.New(orient, "mm", "A4", "")
	e.pdf.SetAutoPageBreak(false, 0)
	e.pdf.SetMargins(e.pageOpt.MarginsMM[0], e.pageOpt.MarginsMM[1], e.pageOpt.MarginsMM[2])
	pw, ph := e.pdf.GetPageSize()
	e.contentW = pw - e.pageOpt.MarginsMM[0] - e.pageOpt.MarginsMM[2]
	e.contentH = ph - e.pageOpt.MarginsMM[1] - e.pageOpt.MarginsMM[3]
	e.pdf.AddPage()
	e.pageStartY = e.pageOpt.MarginsMM[1]
	e.currentY = e.pageStartY
	e.defaultFont = "Helvetica"
}

func (e *Engine) SetHeader(fn elements.HeaderFooterFn) { e.headerFn = fn }
func (e *Engine) SetFooter(fn elements.HeaderFooterFn) { e.footerFn = fn }
func (e *Engine) SetWatermark(w *elements.Watermark) { e.watermark = w }

func (e *Engine) AddPage() {
	e.drawFooter(e.pdf.PageNo())
	e.pdf.AddPage()
	e.pageStartY = e.pageOpt.MarginsMM[1]
	e.currentY = e.pageStartY
	e.drawHeader(e.pdf.PageNo())
	e.drawWatermark()
}

func (e *Engine) ensureSpace(needed float64) bool {
	pageBottom := e.contentH + e.pageOpt.MarginsMM[1]
	if e.currentY+needed > pageBottom {
		e.AddPage()
		return true
	}
	return false
}

func (e *Engine) drawHeader(pageNum int) {
	if e.headerFn == nil {
		return
	}
	res := e.headerFn(pageNum, -1)
	switch v := res.(type) {
	case string:
		e.pdf.SetFont("Helvetica", "B", 10)
		e.pdf.SetY(e.pageOpt.MarginsMM[1] - 5)
		e.pdf.CellFormat(e.contentW, 5, v, "", 0, "C", false, 0, "")
	case *elements.TextElement:
		e.drawTextInternal(v, true)
	}
	e.currentY = e.pageStartY
}

func (e *Engine) drawFooter(pageNum int) {
	if e.footerFn == nil {
		return
	}
	res := e.footerFn(pageNum, -1)
	switch v := res.(type) {
	case string:
		e.pdf.SetFont("Helvetica", "", 9)
		e.pdf.SetY(e.contentH + e.pageOpt.MarginsMM[1] + 2)
		txt := strings.ReplaceAll(v, "{page}", fmt.Sprintf("%d", pageNum))
		e.pdf.CellFormat(e.contentW, 5, txt, "", 0, "C", false, 0, "")
	case *elements.TextElement:
		e.drawTextInternal(v, true)
	}
}

func (e *Engine) drawWatermark() {
	if e.watermark == nil {
		return
	}
	pw, ph := e.pdf.GetPageSize()
	e.pdf.SetAlpha(e.watermark.Opacity, "Normal")
	if e.watermark.ImagePath != "" || len(e.watermark.ImageData) > 0 {
		if e.watermark.Repeat {
			for y := 0.0; y < ph; y += 60 {
				for x := 0.0; x < pw; x += 80 {
					if e.watermark.ImagePath != "" {
						e.pdf.Image(e.watermark.ImagePath, x, y, 50, 0, false, "", 0, "")
					}
				}
			}
		} else {
			x := (pw - 100) / 2
			y := (ph - 100) / 2
			if e.watermark.ImagePath != "" {
				e.pdf.Image(e.watermark.ImagePath, x, y, 100, 0, false, "", 0, "")
			}
		}
	} else if e.watermark.Text != "" {
		style := e.watermark.Style
		if style.FontSize == 0 {
			style.FontSize = 50
		}
		if style.Color == nil {
			style.Color = color.RGBA{200, 200, 200, 60}
		}
		e.setFont(style)
		r, g, b, _ := style.Color.RGBA()
		e.pdf.SetTextColor(int(r>>8), int(g>>8), int(b>>8))
		if e.watermark.Angle == 0 {
			e.watermark.Angle = -45
		}
		if e.watermark.Repeat {
			for y := 30.0; y < ph; y += 60 {
				for x := -30.0; x < pw; x += 100 {
					e.pdf.TransformBegin()
					e.pdf.TransformRotate(e.watermark.Angle, x, y)
					e.pdf.Text(x, y, e.watermark.Text)
					e.pdf.TransformEnd()
				}
			}
		} else {
			x := pw / 2
			y := ph / 2
			e.pdf.TransformBegin()
			e.pdf.TransformRotate(e.watermark.Angle, x, y)
			tw := e.pdf.GetStringWidth(e.watermark.Text)
			e.pdf.Text(x-tw/2, y, e.watermark.Text)
			e.pdf.TransformEnd()
		}
	}
	e.pdf.SetAlpha(1, "Normal")
}

func (e *Engine) setFont(style elements.TextStyle) {
	key := fmt.Sprintf("%s_%d_%f", style.FontFamily, style.FontStyle, style.FontSize)
	if _, ok := e.fontCache[key]; !ok {
		styleStr := ""
		if style.Bold {
			styleStr += "B"
		}
		if style.Italic {
			styleStr += "I"
		}
		if style.Underline {
			styleStr += "U"
		}
		if styleStr == "" {
			styleStr = ""
		}
		e.fontCache[key] = styleStr
		fi := e.ensureFont(style.FontFamily, style.FontStyle)
		if fi != nil && fi.IsCJK {
			cjkName := "CJK_" + fi.Family
			if !e.registeredCJK[cjkName] {
				if fi.Path != "" {
					e.pdf.AddUTF8Font(cjkName, styleStr, fi.Path)
				} else {
					e.pdf.AddUTF8Font(cjkName, styleStr, "")
				}
				e.registeredCJK[cjkName] = true
			}
			e.pdf.SetFont(cjkName, styleStr, style.FontSize)
		} else {
			e.pdf.SetFont(style.FontFamily, styleStr, style.FontSize)
		}
	}
	e.pdf.SetFontSize(style.FontSize)
	if style.Color != nil {
		r, g, b, _ := style.Color.RGBA()
		e.pdf.SetTextColor(int(r>>8), int(g>>8), int(b>>8))
	}
}

func (e *Engine) ensureFont(family string, style int) *fonts.FontInfo {
	if e.fonts == nil {
		return nil
	}
	return e.fonts.Default()
}

func (e *Engine) AddText(t elements.TextElement) {
	e.mu.Lock()
	defer e.mu.Unlock()
	e.drawTextInternal(&t, false)
}

func (e *Engine) drawTextInternal(t *elements.TextElement, isHeader bool) {
	style := t.Style
	if style.FontFamily == "" {
		style = elements.DefaultTextStyle()
	}
	e.setFont(style)
	x := utils.ConvertUnit(t.X, t.Unit, utils.UnitMM)
	y := utils.ConvertUnit(t.Y, t.Unit, utils.UnitMM)
	if x == 0 && y == 0 {
		x = e.pageOpt.MarginsMM[0]
		y = e.currentY
	}
	w := utils.ConvertUnit(t.Width, t.Unit, utils.UnitMM)
	if w == 0 {
		w = e.contentW
	}
	lines := e.splitText(t.Content, w)
	lineH := style.FontSize * 0.35 * style.LineHeight
	totalH := lineH * float64(len(lines))
	if !isHeader && t.AutoPageBreak {
		e.ensureSpace(totalH)
		y = e.currentY
	}
	alignStr := "L"
	switch t.HAlign {
	case elements.HAlignCenter:
		alignStr = "C"
	case elements.HAlignRight:
		alignStr = "R"
	}
	e.pdf.SetXY(x, y)
	for i, line := range lines {
		e.pdf.SetX(x)
		e.pdf.CellFormat(w, lineH, line, "", 0, alignStr, false, 0, "")
		if i < len(lines)-1 {
			e.pdf.Ln(lineH)
		}
	}
	if !isHeader {
		e.currentY = y + totalH + 2
	}
}

func (e *Engine) splitText(s string, w float64) []string {
	runes := []rune(s)
	if len(runes) == 0 {
		return []string{""}
	}
	var lines []string
	var buf strings.Builder
	cw := 0.0
	cws := 0.0
	for i := 0; i < len(runes); i++ {
		r := runes[i]
		charW := e.pdf.GetStringWidth(string(r))
		if r == '\n' {
			lines = append(lines, buf.String())
			buf.Reset()
			cws = 0
			continue
		}
		if cws+charW > w && buf.Len() > 0 {
			lines = append(lines, buf.String())
			buf.Reset()
			cws = 0
			_ = cw
		}
		buf.WriteRune(r)
		cws += charW
	}
	if buf.Len() > 0 {
		lines = append(lines, buf.String())
	}
	if len(lines) == 0 {
		lines = []string{""}
	}
	return lines
}

func (e *Engine) AddImage(img elements.ImageElement) {
	e.mu.Lock()
	defer e.mu.Unlock()
	x := utils.ConvertUnit(img.X, img.Unit, utils.UnitMM)
	y := utils.ConvertUnit(img.Y, img.Unit, utils.UnitMM)
	if x == 0 && y == 0 {
		x = e.pageOpt.MarginsMM[0]
		y = e.currentY
	}
	w := utils.ConvertUnit(img.Width, img.Unit, utils.UnitMM)
	h := utils.ConvertUnit(img.Height, img.Unit, utils.UnitMM)
	path := img.Path
	if path == "" && len(img.Data) > 0 {
		tmp, tpath, _ := utils.TempFile("img_", "")
		tmp.Write(img.Data)
		tmp.Close()
		path = tpath
	}
	if path != "" {
		e.pdf.Image(path, x, y, w, h, false, "", 0, "")
		if h > 0 {
			e.currentY = y + h + 2
		} else {
			e.currentY = y + 30
		}
	}
}

func (e *Engine) AddTable(tbl elements.TableElement) {
	e.mu.Lock()
	defer e.mu.Unlock()
	style := tbl.Style
	if style.FontSize == 0 {
		style = elements.DefaultTableStyle()
	}
	x := utils.ConvertUnit(tbl.X, tbl.Unit, utils.UnitMM)
	y := utils.ConvertUnit(tbl.Y, tbl.Unit, utils.UnitMM)
	if x == 0 && y == 0 {
		x = e.pageOpt.MarginsMM[0]
		y = e.currentY
	}
	w := utils.ConvertUnit(tbl.Width, tbl.Unit, utils.UnitMM)
	if w == 0 {
		w = e.contentW
	}
	colWidths := e.calcColumnWidths(tbl.Columns, w)
	rowH := math.Max(style.MinRowHeight, style.FontSize*0.35*1.5+style.CellPadding*2)
	textStyle := elements.TextStyle{
		FontFamily: style.FontFamily,
		FontSize:   style.FontSize,
	}
	if textStyle.FontFamily == "" {
		textStyle.FontFamily = "Helvetica"
	}
	if style.RepeatHeader {
		e.drawTableRow(x, y, colWidths, rowH, tbl.Columns, nil, &style, true, textStyle)
		y += rowH
	}
	for i, row := range tbl.Data {
		if style.RepeatHeader && e.ensureSpace(rowH) {
			y = e.currentY
			e.drawTableRow(x, y, colWidths, rowH, tbl.Columns, nil, &style, true, textStyle)
			y += rowH
		} else if e.ensureSpace(rowH) {
			y = e.currentY
		}
		bg := color.White
		if style.ZebraStripe && len(style.RowBgColors) > 0 {
			c := style.RowBgColors[i%len(style.RowBgColors)]
			if _, ok := c.(color.Gray16); ok {
				bg = c.(color.Gray16)
			}
		}
		e.drawTableRow(x, y, colWidths, rowH, tbl.Columns, row, &style, false, textStyle)
		if style.ZebraStripe && len(style.RowBgColors) > 0 {
			c := style.RowBgColors[i%len(style.RowBgColors)]
			if rgba, ok := c.(color.RGBA); ok {
				e.setFillColor(rgba)
			}
		} else if bg != color.White {
			e.setFillColor(bg)
		}
		y += rowH
	}
	e.currentY = y + 2
}

func (e *Engine) calcColumnWidths(cols []elements.TableColumn, totalW float64) []float64 {
	widths := make([]float64, len(cols))
	autoCount := 0
	fixedSum := 0.0
	for i, c := range cols {
		cw := utils.ConvertUnit(c.Width, utils.UnitMM, utils.UnitMM)
		if c.AutoWidth || cw == 0 {
			autoCount++
		} else {
			widths[i] = cw
			fixedSum += cw
		}
	}
	if autoCount > 0 {
		autoW := (totalW - fixedSum) / float64(autoCount)
		for i := range widths {
			if widths[i] == 0 {
				widths[i] = autoW
			}
		}
	}
	return widths
}

func (e *Engine) drawTableRow(x, y float64, widths []float64, rowH float64,
	cols []elements.TableColumn, row map[string]interface{}, style *elements.TableStyle,
	isHeader bool, ts elements.TextStyle) {
	cx := x
	for i, col := range cols {
		cw := widths[i]
		cellText := col.Header
		if !isHeader && row != nil {
			cellText = fmt.Sprintf("%v", row[col.Key])
		}
		if isHeader {
			e.setFillColor(style.HeaderBgColor)
			e.pdf.SetFillColor(240, 240, 240)
		}
		e.pdf.SetDrawColor(0, 0, 0)
		e.pdf.Rect(cx, y, cw, rowH, "DF")
		e.setFont(ts)
		if isHeader {
			r, g, b, _ := style.HeaderTextColor.RGBA()
			e.pdf.SetTextColor(int(r>>8), int(g>>8), int(b>>8))
			oldSize := ts.FontSize
			ts.Bold = true
			_ = oldSize
		}
		alignStr := "L"
		switch col.HAlign {
		case elements.HAlignCenter:
			alignStr = "C"
		case elements.HAlignRight:
			alignStr = "R"
		}
		pad := style.CellPadding
		e.pdf.SetXY(cx+pad, y+pad/2)
		lines := e.splitText(cellText, cw-pad*2)
		lh := (rowH - pad) / math.Max(float64(len(lines)), 1)
		for li, ln := range lines {
			e.pdf.SetX(cx + pad)
			e.pdf.CellFormat(cw-pad*2, lh, ln, "", 0, alignStr, false, 0, "")
			if li < len(lines)-1 {
				e.pdf.Ln(lh)
			}
		}
		cx += cw
	}
}

func (e *Engine) setFillColor(c color.Color) {
	r, g, b, _ := c.RGBA()
	e.pdf.SetFillColor(int(r>>8), int(g>>8), int(b>>8))
}

func (e *Engine) AddLine(l elements.LineElement) {
	e.mu.Lock()
	defer e.mu.Unlock()
	x := utils.ConvertUnit(l.X, l.Unit, utils.UnitMM)
	y := utils.ConvertUnit(l.Y, l.Unit, utils.UnitMM)
	x2 := utils.ConvertUnit(l.X2, l.Unit, utils.UnitMM)
	y2 := utils.ConvertUnit(l.Y2, l.Unit, utils.UnitMM)
	if l.Color != nil {
		r, g, b, _ := l.Color.RGBA()
		e.pdf.SetDrawColor(int(r>>8), int(g>>8), int(b>>8))
	}
	w := l.Width
	if w == 0 {
		w = 0.2
	}
	e.pdf.SetLineWidth(w)
	if len(l.DashPattern) > 0 {
		e.pdf.SetDashPattern(l.DashPattern, 0)
	}
	e.pdf.Line(x, y, x2, y2)
	e.pdf.SetDashPattern([]float64{}, 0)
	e.currentY = math.Max(e.currentY, math.Max(y, y2)+1)
}

func (e *Engine) AddRect(r elements.RectElement) {
	e.mu.Lock()
	defer e.mu.Unlock()
	x := utils.ConvertUnit(r.X, r.Unit, utils.UnitMM)
	y := utils.ConvertUnit(r.Y, r.Unit, utils.UnitMM)
	w := utils.ConvertUnit(r.Width, r.Unit, utils.UnitMM)
	h := utils.ConvertUnit(r.Height, r.Unit, utils.UnitMM)
	mode := ""
	if r.FillColor != nil {
		mode += "F"
		rc, g, b, _ := r.FillColor.RGBA()
		e.pdf.SetFillColor(int(rc>>8), int(g>>8), int(b>>8))
	}
	if r.StrokeColor != nil || r.StrokeWidth > 0 {
		mode += "D"
		if r.StrokeColor != nil {
			rc, g, b, _ := r.StrokeColor.RGBA()
			e.pdf.SetDrawColor(int(rc>>8), int(g>>8), int(b>>8))
		}
		if r.StrokeWidth > 0 {
			e.pdf.SetLineWidth(r.StrokeWidth)
		}
	}
	if mode == "" {
		mode = "D"
	}
	if r.Radius > 0 {
		e.pdf.Rect(x, y, w, h, mode)
	} else {
		e.pdf.Rect(x, y, w, h, mode)
	}
	e.currentY = math.Max(e.currentY, y+h+1)
}

func (e *Engine) AddCircle(c elements.CircleElement) {
	e.mu.Lock()
	defer e.mu.Unlock()
	x := utils.ConvertUnit(c.X, c.Unit, utils.UnitMM)
	y := utils.ConvertUnit(c.Y, c.Unit, utils.UnitMM)
	mode := ""
	if c.FillColor != nil {
		mode += "F"
		rc, g, b, _ := c.FillColor.RGBA()
		e.pdf.SetFillColor(int(rc>>8), int(g>>8), int(b>>8))
	}
	if c.StrokeColor != nil || c.StrokeWidth > 0 {
		mode += "D"
		if c.StrokeColor != nil {
			rc, g, b, _ := c.StrokeColor.RGBA()
			e.pdf.SetDrawColor(int(rc>>8), int(g>>8), int(b>>8))
		}
		if c.StrokeWidth > 0 {
			e.pdf.SetLineWidth(c.StrokeWidth)
		}
	}
	if mode == "" {
		mode = "D"
	}
	e.pdf.Circle(x, y, c.Radius, mode)
	e.currentY = math.Max(e.currentY, y+c.Radius*2+1)
}

func (e *Engine) AddLink(l elements.LinkElement) {
	e.mu.Lock()
	defer e.mu.Unlock()
	x := utils.ConvertUnit(l.X, l.Unit, utils.UnitMM)
	y := utils.ConvertUnit(l.Y, l.Unit, utils.UnitMM)
	w := utils.ConvertUnit(l.Width, l.Unit, utils.UnitMM)
	h := utils.ConvertUnit(l.Height, l.Unit, utils.UnitMM)
	if l.Text != "" {
		s := l.Style
		if s.FontFamily == "" {
			s = elements.DefaultTextStyle()
		}
		s.Underline = true
		if s.Color == nil {
			s.Color = color.RGBA{0, 0, 255, 255}
		}
		if l.URL != "" {
			e.pdf.SetXY(x, y)
			e.pdf.CellFormat(w, h, l.Text, "", 0, "L", false, 0, l.URL)
			e.currentY = y + h
		} else {
			e.pdf.SetXY(x, y)
			e.pdf.Cell(w, h, l.Text)
			e.currentY = y + h
		}
	}
}

func (e *Engine) AddQRCode(q elements.QRCodeElement) {
	e.mu.Lock()
	defer e.mu.Unlock()
	x := utils.ConvertUnit(q.X, q.Unit, utils.UnitMM)
	y := utils.ConvertUnit(q.Y, q.Unit, utils.UnitMM)
	size := utils.ConvertUnit(q.Size, q.Unit, utils.UnitMM)
	if size == 0 {
		size = 30
	}
	margin := 1.0
	_ = margin
	e.pdf.SetDrawColor(80, 80, 80)
	e.pdf.Rect(x, y, size, size, "D")
	e.pdf.SetFillColor(255, 255, 255)
	e.pdf.Rect(x+0.2, y+0.2, size-0.4, size-0.4, "F")
	content := q.Content
	if len(content) > 60 {
		content = content[:57] + "..."
	}
	fontSize := 3.5
	if size > 40 {
		fontSize = 4.5
	}
	e.pdf.SetFont(e.defaultFont, "", fontSize)
	e.pdf.SetTextColor(40, 40, 40)
	innerPad := 1.5
	e.pdf.SetXY(x+innerPad, y+innerPad)
	e.pdf.MultiCell(size-2*innerPad, fontSize+0.5, content, "", "L", false)
	e.pdf.SetFont(e.defaultFont, "", fontSize)
	e.pdf.SetTextColor(120, 120, 120)
	e.pdf.SetXY(x+innerPad, y+size-innerPad-fontSize-0.5)
	e.pdf.Cell(size-2*innerPad, fontSize+0.5, "QR: "+content[:minInt(len(content), 20)])
	e.currentY = math.Max(e.currentY, y+size+1)
	_ = x
}

func (e *Engine) AddBookmark(b elements.BookmarkElement) {
	e.mu.Lock()
	defer e.mu.Unlock()
	e.bookmarks = append(e.bookmarks, b)
}

func (e *Engine) AddAnnotation(a elements.AnnotationElement) {
	e.mu.Lock()
	defer e.mu.Unlock()
	e.annotations = append(e.annotations, a)
}

func (e *Engine) AddAttachment(a elements.AttachmentElement) {
	e.mu.Lock()
	defer e.mu.Unlock()
	e.attachments = append(e.attachments, a)
}

func (e *Engine) Ln(h float64) {
	e.mu.Lock()
	defer e.mu.Unlock()
	if h == 0 {
		h = 5
	}
	e.currentY += h
}

func (e *Engine) GetY() float64 { return e.currentY }
func (e *Engine) SetY(y float64) {
	e.mu.Lock()
	defer e.mu.Unlock()
	e.currentY = y
}

func (e *Engine) Output() ([]byte, error) {
	e.mu.Lock()
	defer e.mu.Unlock()
	if e.pdf.PageNo() > 0 {
		e.drawFooter(e.pdf.PageNo())
	}
	var buf bytes.Buffer
	err := e.pdf.Output(&buf)
	if err != nil {
		return nil, apperr.PDFGeneration("output pdf", err)
	}
	return buf.Bytes(), nil
}

func (e *Engine) OutputFile(path string) error {
	b, err := e.Output()
	if err != nil {
		return err
	}
	return ioutil.WriteFile(path, b, 0644)
}

func (e *Engine) PageCount() int {
	return e.pdf.PageNo()
}

func minInt(a, b int) int {
	if a < b {
		return a
	}
	return b
}
