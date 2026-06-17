package elements

import (
	"image/color"

	"github.com/pdfmaster/pdfcore/internal/utils"
)

type HAlignment int
type VAlignment int

const (
	HAlignLeft   HAlignment = 0
	HAlignCenter HAlignment = 1
	HAlignRight  HAlignment = 2
)

const (
	VAlignTop    VAlignment = 0
	VAlignMiddle VAlignment = 1
	VAlignBottom VAlignment = 2
)

type Position struct {
	X    float64
	Y    float64
	Unit utils.Unit
}

type TextStyle struct {
	FontFamily string
	FontStyle  int
	FontSize   float64
	Color      color.Color
	Bold       bool
	Italic     bool
	Underline  bool
	LineHeight float64
	CharSpacing float64
}

type TableStyle struct {
	BorderWidth     float64
	BorderColor     color.Color
	HeaderBgColor   color.Color
	HeaderTextColor color.Color
	RowBgColors     []color.Color
	ZebraStripe     bool
	CellPadding      float64
	FontSize         float64
	FontFamily       string
	RepeatHeader     bool
	MinRowHeight    float64
}

type TextElement struct {
	Position
	Width       float64
	Height      float64
	Content     string
	Style       TextStyle
	HAlign      HAlignment
	VAlign      VAlignment
	AutoWrap    bool
	AutoPageBreak bool
}

type ImageElement struct {
	Position
	Width      float64
	Height     float64
	Path       string
	Data       []byte
	FitMode    string
}

type TableColumn struct {
	Header    string
	Key       string
	Width     float64
	AutoWidth bool
	HAlign    HAlignment
}

type TableElement struct {
	Position
	Width     float64
	Columns   []TableColumn
	Data      []map[string]interface{}
	Style     TableStyle
}

type LineElement struct {
	Position
	X2         float64
	Y2         float64
	Width     float64
	Color     color.Color
	DashPattern []float64
}

type RectElement struct {
	Position
	Width      float64
	Height     float64
	FillColor  color.Color
	StrokeColor color.Color
	StrokeWidth float64
	Radius     float64
}

type CircleElement struct {
	Position
	Radius     float64
	FillColor  color.Color
	StrokeColor color.Color
	StrokeWidth float64
}

type BarcodeElement struct {
	Position
	Width      float64
	Height     float64
	Content    string
	Type       string
	ShowText   bool
}

type QRCodeElement struct {
	Position
	Size       float64
	Content    string
	Level      byte
}

type LinkElement struct {
	Position
	Width      float64
	Height     float64
	URL        string
	Text       string
	Style      TextStyle
}

type BookmarkElement struct {
	Title      string
	Level      int
	Page       int
}

type AnnotationElement struct {
	Position
	Width      float64
	Height     float64
	Content    string
	Title      string
	Open       bool
	Icon       string
}

type AttachmentElement struct {
	FilePath string
	FileName string
	Desc     string
}

type HeaderFooterFn func(pageNum, totalPages int) interface{}

type Watermark struct {
	Text       string
	Style      TextStyle
	Angle      float64
	Opacity    float64
	ImagePath  string
	ImageData  []byte
	Repeat     bool
	Position
}

type PageOption struct {
	PageWidthMM  [2]float64
	MarginsMM   [4]float64
	Orientation string
}

func DefaultPageOption() PageOption {
	return PageOption{
		PageWidthMM:  [2]float64{210, 297},
		MarginsMM:   [4]float64{20, 20, 20, 20},
		Orientation: "portrait",
	}
}

func DefaultTextStyle() TextStyle {
	return TextStyle{
		FontFamily: "Helvetica",
		FontSize:   11,
		Color:      color.Black,
		LineHeight: 1.5,
	}
}

func DefaultTableStyle() TableStyle {
	return TableStyle{
		BorderWidth:     0.2,
		BorderColor:     color.Black,
		HeaderBgColor:  color.RGBA{240, 240, 240, 255},
		HeaderTextColor: color.Black,
		ZebraStripe:     true,
		RowBgColors:     []color.Color{
			color.White,
			color.RGBA{250, 250, 250, 255},
		},
		CellPadding:  2,
		FontSize:    10,
		RepeatHeader: true,
	}
}

func Pt(v float64) float64 { return utils.ToPT(v, utils.UnitPT) }
func Mm(v float64) float64 { return utils.ToMM(v, utils.UnitMM) }
