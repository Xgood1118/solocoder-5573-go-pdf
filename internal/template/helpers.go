package template

import (
	"fmt"
	"math"
	"reflect"
	"strconv"
	"strings"
	"time"

	"github.com/aymerick/raymond"
	"github.com/pdfmaster/pdfcore/internal/utils"
)

func RegisterBuiltinHelpers() {
	raymond.RegisterHelper("date", dateHelper)
	raymond.RegisterHelper("formatDate", formatDateHelper)
	raymond.RegisterHelper("formatNumber", formatNumberHelper)
	raymond.RegisterHelper("formatCurrency", formatCurrencyHelper)
	raymond.RegisterHelper("uppercase", strings.ToUpper)
	raymond.RegisterHelper("lowercase", strings.ToLower)
	raymond.RegisterHelper("trim", strings.TrimSpace)
	raymond.RegisterHelper("capitalize", capitalizeHelper)
	raymond.RegisterHelper("truncate", truncateHelper)
	raymond.RegisterHelper("default", defaultHelper)
	raymond.RegisterHelper("replace", replaceHelper)
	raymond.RegisterHelper("join", joinHelper)
	raymond.RegisterHelper("eq", eqHelper)
	raymond.RegisterHelper("ne", neHelper)
	raymond.RegisterHelper("gt", gtHelper)
	raymond.RegisterHelper("lt", ltHelper)
	raymond.RegisterHelper("gte", gteHelper)
	raymond.RegisterHelper("lte", lteHelper)
	raymond.RegisterHelper("and", andHelper)
	raymond.RegisterHelper("or", orHelper)
	raymond.RegisterHelper("not", notHelper)
	raymond.RegisterHelper("in", inHelper)
	raymond.RegisterHelper("length", lengthHelper)
	raymond.RegisterHelper("mathAdd", mathAddHelper)
	raymond.RegisterHelper("mathSub", mathSubHelper)
	raymond.RegisterHelper("mathMul", mathMulHelper)
	raymond.RegisterHelper("mathDiv", mathDivHelper)
	raymond.RegisterHelper("abs", absHelper)
	raymond.RegisterHelper("round", roundHelper)
	raymond.RegisterHelper("json", jsonHelper)
	raymond.RegisterHelper("uuid", uuidHelper)
	raymond.RegisterHelper("now", nowHelper)
	raymond.RegisterHelper("substr", substrHelper)
	raymond.RegisterHelper("repeat", repeatHelper)
	raymond.RegisterHelper("md5", md5Helper)
}

func dateHelper(format string) string {
	return utils.FormatDate(time.Now(), format)
}

func formatDateHelper(dateStr, format string) string {
	if t, err := time.Parse(time.RFC3339, dateStr); err == nil {
		return utils.FormatDate(t, format)
	}
	if t, err := time.Parse("2006-01-02 15:04:05", dateStr); err == nil {
		return utils.FormatDate(t, format)
	}
	return dateStr
}

func formatNumberHelper(v interface{}, decimals int) string {
	return utils.FormatNumber(v, decimals)
}

func formatCurrencyHelper(v interface{}, symbol string, decimals int) string {
	num := utils.FormatNumber(v, decimals)
	if symbol == "" {
		symbol = "¥"
	}
	return symbol + num
}

func capitalizeHelper(s string) string {
	s = strings.TrimSpace(s)
	if s == "" {
		return s
	}
	r := []rune(s)
	if r[0] >= 'a' && r[0] <= 'z' {
		r[0] -= 32
	}
	return string(r)
}

func truncateHelper(s string, n int) string {
	runes := []rune(s)
	if len(runes) <= n {
		return s
	}
	return string(runes[:n]) + "..."
}

func defaultHelper(v interface{}, def interface{}) interface{} {
	if v == nil {
		return def
	}
	if reflect.ValueOf(v).IsZero() {
		return def
	}
	return v
}

func replaceHelper(s, old, new string) string {
	return strings.ReplaceAll(s, old, new)
}

func joinHelper(items interface{}, sep string) string {
	v := reflect.ValueOf(items)
	if v.Kind() != reflect.Slice || v.Len() == 0 {
		return ""
	}
	parts := make([]string, v.Len())
	for i := 0; i < v.Len(); i++ {
		parts[i] = fmt.Sprintf("%v", v.Index(i).Interface())
	}
	return strings.Join(parts, sep)
}

func eqHelper(a, b interface{}) bool {
	return reflect.DeepEqual(a, b)
}

func neHelper(a, b interface{}) bool {
	return !reflect.DeepEqual(a, b)
}

func toFloat(v interface{}) (float64, bool) {
	switch n := v.(type) {
	case int:
		return float64(n), true
	case int64:
		return float64(n), true
	case float64:
		return n, true
	case string:
		if f, err := strconv.ParseFloat(n, 64); err == nil {
			return f, true
		}
	}
	return 0, false
}

func gtHelper(a, b interface{}) bool {
	af, ao := toFloat(a)
	bf, bo := toFloat(b)
	if ao && bo {
		return af > bf
	}
	return fmt.Sprintf("%v", a) > fmt.Sprintf("%v", b)
}

func ltHelper(a, b interface{}) bool {
	af, ao := toFloat(a)
	bf, bo := toFloat(b)
	if ao && bo {
		return af < bf
	}
	return fmt.Sprintf("%v", a) < fmt.Sprintf("%v", b)
}

func gteHelper(a, b interface{}) bool {
	af, ao := toFloat(a)
	bf, bo := toFloat(b)
	if ao && bo {
		return af >= bf
	}
	return fmt.Sprintf("%v", a) >= fmt.Sprintf("%v", b)
}

func lteHelper(a, b interface{}) bool {
	af, ao := toFloat(a)
	bf, bo := toFloat(b)
	if ao && bo {
		return af <= bf
	}
	return fmt.Sprintf("%v", a) <= fmt.Sprintf("%v", b)
}

func andHelper(a, b interface{}) bool {
	return isTruthy(a) && isTruthy(b)
}

func orHelper(a, b interface{}) bool {
	return isTruthy(a) || isTruthy(b)
}

func notHelper(a interface{}) bool {
	return !isTruthy(a)
}

func inHelper(item, list interface{}) bool {
	lv := reflect.ValueOf(list)
	if lv.Kind() != reflect.Slice {
		return false
	}
	for i := 0; i < lv.Len(); i++ {
		if reflect.DeepEqual(item, lv.Index(i).Interface()) {
			return true
		}
	}
	return false
}

func isTruthy(v interface{}) bool {
	if v == nil {
		return false
	}
	rv := reflect.ValueOf(v)
	switch rv.Kind() {
	case reflect.Bool:
		return rv.Bool()
	case reflect.String, reflect.Slice, reflect.Map, reflect.Array:
		return rv.Len() > 0
	case reflect.Int, reflect.Int8, reflect.Int16, reflect.Int32, reflect.Int64:
		return rv.Int() != 0
	case reflect.Float32, reflect.Float64:
		return rv.Float() != 0
	}
	return true
}

func lengthHelper(v interface{}) int {
	rv := reflect.ValueOf(v)
	switch rv.Kind() {
	case reflect.String, reflect.Slice, reflect.Map, reflect.Array:
		return rv.Len()
	}
	return 0
}

func mathAddHelper(a, b interface{}) float64 {
	af, _ := toFloat(a)
	bf, _ := toFloat(b)
	return af + bf
}

func mathSubHelper(a, b interface{}) float64 {
	af, _ := toFloat(a)
	bf, _ := toFloat(b)
	return af - bf
}

func mathMulHelper(a, b interface{}) float64 {
	af, _ := toFloat(a)
	bf, _ := toFloat(b)
	return af * bf
}

func mathDivHelper(a, b interface{}) float64 {
	af, _ := toFloat(a)
	bf, _ := toFloat(b)
	if bf == 0 {
		return 0
	}
	return af / bf
}

func absHelper(v interface{}) float64 {
	f, _ := toFloat(v)
	return math.Abs(f)
}

func roundHelper(v interface{}, decimals int) float64 {
	f, _ := toFloat(v)
	pow := math.Pow(10, float64(decimals))
	return math.Round(f*pow) / pow
}

func jsonHelper(v interface{}) string {
	return fmt.Sprintf("%+v", v)
}

func uuidHelper() string {
	return utils.RandomID()
}

func nowHelper(format string) string {
	if format == "" {
		format = "2006-01-02 15:04:05"
	}
	return time.Now().Format(format)
}

func substrHelper(s string, start, length int) string {
	r := []rune(s)
	if start < 0 {
		start = len(r) + start
	}
	if start < 0 {
		start = 0
	}
	if start >= len(r) {
		return ""
	}
	end := start + length
	if end > len(r) {
		end = len(r)
	}
	return string(r[start:end])
}

func repeatHelper(s string, n int) string {
	return strings.Repeat(s, n)
}

func md5Helper(s string) string {
	return utils.MD5Hash([]byte(s))
}