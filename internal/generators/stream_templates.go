package generators

import (
	"bytes"
	"fmt"
	"image/color"
	"strings"
	"time"

	"github.com/pdfmaster/pdfcore/internal/elements"
	"github.com/pdfmaster/pdfcore/internal/fonts"
	"github.com/pdfmaster/pdfcore/internal/layout"
)

type streamTemplate func(fm *fonts.Manager, data map[string]interface{}) ([]byte, error)

var streamTemplates = map[string]streamTemplate{
	"invoice":          renderInvoiceStream,
	"contract":         renderContractStream,
	"resume":           renderResumeStream,
	"report":           renderReportStream,
	"certificate":      renderCertificateStream,
	"business_card":    renderBusinessCardStream,
	"meeting_minutes":  renderMeetingMinutesStream,
	"receipt":          renderReceiptStream,
	"quotation":        renderQuotationStream,
	"delivery_order":   renderDeliveryOrderStream,
}

func IsStreamTemplate(id string) bool {
	_, ok := streamTemplates[id]
	return ok
}

func RenderStreamTemplate(id string, fm *fonts.Manager, data map[string]interface{}) ([]byte, error) {
	fn, ok := streamTemplates[id]
	if !ok {
		return nil, nil
	}
	return fn(fm, data)
}

func newStreamEngine(fm *fonts.Manager) *layout.Engine {
	opt := elements.DefaultPageOption()
	return layout.NewEngine(fm, opt)
}

func mkText(content string, size float64, bold bool, align elements.HAlignment, extraColor ...color.Color) elements.TextElement {
	style := elements.DefaultTextStyle()
	style.FontSize = size
	style.Bold = bold
	if len(extraColor) > 0 {
		style.Color = extraColor[0]
	}
	return elements.TextElement{
		Content:     content,
		Style:       style,
		HAlign:      align,
		AutoWrap:    true,
		AutoPageBreak: true,
	}
}

func mkTable(headers []string, rows [][]string, colWidths []float64) elements.TableElement {
	cols := make([]elements.TableColumn, len(headers))
	for i, h := range headers {
		cols[i] = elements.TableColumn{
			Header: h,
			Key:    fmt.Sprintf("c%d", i),
		}
		if len(colWidths) > i && colWidths[i] > 0 {
			cols[i].Width = colWidths[i]
		} else {
			cols[i].AutoWidth = true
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
	return elements.TableElement{
		Columns: cols,
		Data:    data,
		Style:   style,
	}
}

func sval(data map[string]interface{}, key, def string) string {
	if v, ok := data[key]; ok && v != nil {
		switch x := v.(type) {
		case string:
			return x
		case float64:
			return fmt.Sprintf("%g", x)
		case int:
			return fmt.Sprintf("%d", x)
		default:
			return fmt.Sprintf("%v", x)
		}
	}
	return def
}

func asRows(items interface{}) []map[string]interface{} {
	if arr, ok := items.([]map[string]interface{}); ok {
		return arr
	}
	if arr, ok := items.([]interface{}); ok {
		out := make([]map[string]interface{}, len(arr))
		for i, v := range arr {
			if m, ok := v.(map[string]interface{}); ok {
				out[i] = m
			} else {
				out[i] = map[string]interface{}{"value": v}
			}
		}
		return out
	}
	return nil
}

// ----------------- INVOICE -----------------
func renderInvoiceStream(fm *fonts.Manager, data map[string]interface{}) ([]byte, error) {
	e := newStreamEngine(fm)
	e.SetFooter(func(p, t int) interface{} {
		return fmt.Sprintf("第 %d / %d 页", p, t)
	})

	e.AddText(mkText("INVOICE / 发票", 22, true, elements.HAlignCenter, color.RGBA{30, 80, 160, 255}))
	e.Ln(4)

	e.AddText(mkText(fmt.Sprintf("发票编号: %s    日期: %s",
		sval(data, "invoice_no", "INV-"+time.Now().Format("20060102-001")),
		sval(data, "date", time.Now().Format("2006-01-02"))), 10, false, elements.HAlignLeft))

	e.AddText(mkText(fmt.Sprintf("客户: %s\n地址: %s\n联系: %s",
		sval(data, "customer", "客户名称"),
		sval(data, "customer_address", "客户地址"),
		sval(data, "customer_contact", "")), 10, false, elements.HAlignLeft))
	e.Ln(4)

	items := asRows(data["items"])
	headers := []string{"序号", "品名", "规格", "数量", "单价", "金额"}
	widths := []float64{14, 50, 30, 18, 25, 25}
	rows := [][]string{}
	total := 0.0
	for i, it := range items {
		qty, _ := it["quantity"].(float64)
		if qty == 0 {
			qty = 1
		}
		price, _ := it["price"].(float64)
		amount := qty * price
		if amount == 0 {
			if a, ok := it["amount"].(float64); ok {
				amount = a
			}
		}
		total += amount
		rows = append(rows, []string{
			fmt.Sprintf("%d", i+1),
			sval(it, "name", sval(it, "description", "-")),
			sval(it, "spec", ""),
			fmt.Sprintf("%g", qty),
			fmt.Sprintf("%.2f", price),
			fmt.Sprintf("%.2f", amount),
		})
	}
	if len(rows) == 0 {
		rows = append(rows, []string{"1", "咨询服务", "标准", "1", "1000.00", "1000.00"})
		total = 1000
	}
	e.AddTable(mkTable(headers, rows, widths))
	e.Ln(3)

	e.AddText(mkText(fmt.Sprintf("合计金额: ¥ %.2f  (大写: %s)", total, toChineseAmount(total)), 12, true, elements.HAlignRight))
	e.Ln(3)

	if bank := sval(data, "bank", ""); bank != "" {
		e.AddText(mkText(fmt.Sprintf("开户行: %s  账户: %s", bank, sval(data, "bank_account", "")), 10, false, elements.HAlignLeft))
	}
	e.AddText(mkText(fmt.Sprintf("开票人: %s    审核: %s", sval(data, "issuer", "开票人"), sval(data, "reviewer", "审核人")), 10, false, elements.HAlignLeft))

	return e.Output()
}

func toChineseAmount(n float64) string {
	digits := []string{"零", "壹", "贰", "叁", "肆", "伍", "陆", "柒", "捌", "玖"}
	units := []string{"", "拾", "佰", "仟", "万", "拾", "佰", "仟", "亿"}
	if n == 0 {
		return "零元整"
	}
	yuan := int64(n)
	var buf bytes.Buffer
	s := fmt.Sprintf("%d", yuan)
	for i, ch := range s {
		d := int(ch - '0')
		u := len(s) - 1 - i
		if d == 0 {
			continue
		}
		buf.WriteString(digits[d])
		buf.WriteString(units[u])
	}
	buf.WriteString("元整")
	return buf.String()
}

// ----------------- CONTRACT -----------------
func renderContractStream(fm *fonts.Manager, data map[string]interface{}) ([]byte, error) {
	e := newStreamEngine(fm)
	e.SetFooter(func(p, t int) interface{} { return fmt.Sprintf("第 %d / %d 页", p, t) })

	title := sval(data, "title", "合同")
	e.AddText(mkText(title, 20, true, elements.HAlignCenter))
	e.Ln(6)

	partyA := sval(data, "party_a", "甲方：____________________")
	partyB := sval(data, "party_b", "乙方：____________________")
	e.AddText(mkText(partyA, 11, false, elements.HAlignLeft))
	e.AddText(mkText(partyB, 11, false, elements.HAlignLeft))
	e.Ln(4)

	body := sval(data, "body", `
鉴于甲方委托乙方提供服务，经双方友好协商，达成如下协议：

第一条 服务内容
乙方按约定向甲方提供合同项下的服务，服务标准以双方确认的附件为准。

第二条 合同期限
自____年__月__日起至____年__月__日止。

第三条 合同金额及支付
合同总金额为人民币________元（大写：____________________）。
甲方应在合同签订后__个工作日内支付__%预付款，验收合格后__个工作日内支付尾款。

第四条 保密义务
双方对因本合同而知悉的对方商业秘密负有保密义务，保密期限为合同终止后__年。

第五条 违约责任
任何一方违反本合同约定的，应承担违约责任，并赔偿由此给对方造成的损失。

第六条 争议解决
因本合同引起的争议，双方应友好协商解决；协商不成的，提交合同签订地人民法院管辖。

第七条 其他
本合同一式两份，甲乙双方各执一份，自双方签字盖章之日起生效。
`)
	for _, para := range strings.Split(strings.TrimSpace(body), "\n") {
		if strings.TrimSpace(para) == "" {
			e.Ln(2)
			continue
		}
		e.AddText(mkText(para, 11, false, elements.HAlignLeft))
	}
	e.Ln(10)

	e.AddText(mkText("甲方（盖章）：                         乙方（盖章）：", 11, false, elements.HAlignLeft))
	e.Ln(14)
	e.AddText(mkText(fmt.Sprintf("签字：                                    签字："), 11, false, elements.HAlignLeft))
	e.Ln(4)
	e.AddText(mkText(fmt.Sprintf("日期：%s                              日期：%s",
		sval(data, "date_a", "____年__月__日"),
		sval(data, "date_b", "____年__月__日")), 11, false, elements.HAlignLeft))

	return e.Output()
}

// ----------------- RESUME -----------------
func renderResumeStream(fm *fonts.Manager, data map[string]interface{}) ([]byte, error) {
	e := newStreamEngine(fm)
	e.SetFooter(func(p, t int) interface{} { return fmt.Sprintf("第 %d / %d 页", p, t) })

	name := sval(data, "name", "张三")
	e.AddText(mkText(name, 22, true, elements.HAlignCenter))
	title := sval(data, "title", "高级软件工程师")
	e.AddText(mkText(title, 13, false, elements.HAlignCenter, color.RGBA{80, 80, 80, 255}))
	e.Ln(3)

	info := fmt.Sprintf("手机: %s    邮箱: %s    地址: %s",
		sval(data, "phone", "138-0000-0000"),
		sval(data, "email", "zhangsan@example.com"),
		sval(data, "address", "北京市朝阳区"))
	e.AddText(mkText(info, 10, false, elements.HAlignCenter))
	e.Ln(5)

	e.AddText(mkText("▎ 个人简介", 14, true, elements.HAlignLeft, color.RGBA{30, 80, 160, 255}))
	summary := sval(data, "summary", "8 年软件开发经验，精通 Go/Python，擅长高并发后端系统设计与实现。")
	e.AddText(mkText(summary, 11, false, elements.HAlignLeft))
	e.Ln(4)

	e.AddText(mkText("▎ 工作经历", 14, true, elements.HAlignLeft, color.RGBA{30, 80, 160, 255}))
	exps := asRows(data["experience"])
	if len(exps) == 0 {
		exps = []map[string]interface{}{
			{"company": "某某科技有限公司", "role": "高级工程师", "period": "2020 - 至今",
				"description": "负责核心交易系统的设计与开发，支撑每日百万级订单处理。"},
			{"company": "某某互联网公司", "role": "软件工程师", "period": "2016 - 2020",
				"description": "参与多个微服务项目，在分布式事务、高可用方向有深入实践。"},
		}
	}
	for _, e2 := range exps {
		e.AddText(mkText(fmt.Sprintf("%s    %s    %s",
			sval(e2, "company", ""), sval(e2, "role", ""), sval(e2, "period", "")), 12, true, elements.HAlignLeft))
		e.AddText(mkText(sval(e2, "description", ""), 11, false, elements.HAlignLeft))
		e.Ln(2)
	}
	e.Ln(2)

	e.AddText(mkText("▎ 教育背景", 14, true, elements.HAlignLeft, color.RGBA{30, 80, 160, 255}))
	edus := asRows(data["education"])
	if len(edus) == 0 {
		edus = []map[string]interface{}{
			{"school": "某某大学", "degree": "计算机科学 本科", "period": "2012 - 2016"},
		}
	}
	for _, ed := range edus {
		e.AddText(mkText(fmt.Sprintf("%s    %s    %s",
			sval(ed, "school", ""), sval(ed, "degree", ""), sval(ed, "period", "")), 11, true, elements.HAlignLeft))
	}
	e.Ln(4)

	e.AddText(mkText("▎ 技能", 14, true, elements.HAlignLeft, color.RGBA{30, 80, 160, 255}))
	e.AddText(mkText(sval(data, "skills", "Go, Python, Java, Kubernetes, MySQL, Redis, Kafka, Docker"), 11, false, elements.HAlignLeft))

	return e.Output()
}

// ----------------- REPORT -----------------
func renderReportStream(fm *fonts.Manager, data map[string]interface{}) ([]byte, error) {
	e := newStreamEngine(fm)
	e.SetFooter(func(p, t int) interface{} { return fmt.Sprintf("第 %d / %d 页", p, t) })

	e.AddText(mkText(sval(data, "title", "工作报告"), 20, true, elements.HAlignCenter))
	e.AddText(mkText(fmt.Sprintf("报告日期: %s    编制人: %s",
		sval(data, "date", time.Now().Format("2006-01-02")),
		sval(data, "author", "编制人")), 11, false, elements.HAlignCenter, color.RGBA{100, 100, 100, 255}))
	e.Ln(5)

	e.AddText(mkText("一、工作概述", 14, true, elements.HAlignLeft, color.RGBA{30, 80, 160, 255}))
	e.AddText(mkText(sval(data, "overview", "本报告汇总了本周/本月的主要工作内容、成果及后续计划。"), 11, false, elements.HAlignLeft))
	e.Ln(3)

	e.AddText(mkText("二、重点工作", 14, true, elements.HAlignLeft, color.RGBA{30, 80, 160, 255}))
	items := asRows(data["highlights"])
	if len(items) == 0 {
		items = []map[string]interface{}{
			{"title": "项目一", "detail": "完成 XXX 模块开发，覆盖 100% 测试用例。"},
			{"title": "项目二", "detail": "优化 XXX 系统性能，TPS 提升 30%。"},
			{"title": "团队建设", "detail": "组织内部技术分享 3 次，覆盖 50+ 人次。"},
		}
	}
	for i, it := range items {
		e.AddText(mkText(fmt.Sprintf("%d. %s", i+1, sval(it, "title", "")), 12, true, elements.HAlignLeft))
		e.AddText(mkText(sval(it, "detail", ""), 11, false, elements.HAlignLeft))
		e.Ln(1)
	}
	e.Ln(3)

	metrics := asRows(data["metrics"])
	if len(metrics) > 0 {
		e.AddText(mkText("三、数据指标", 14, true, elements.HAlignLeft, color.RGBA{30, 80, 160, 255}))
		headers := []string{"指标", "本周/本月", "上周/上月", "环比"}
		widths := []float64{60, 35, 35, 35}
		rows := [][]string{}
		for _, m := range metrics {
			rows = append(rows, []string{
				sval(m, "name", "-"),
				sval(m, "current", "-"),
				sval(m, "previous", "-"),
				sval(m, "delta", "-"),
			})
		}
		e.AddTable(mkTable(headers, rows, widths))
		e.Ln(3)
	}

	e.AddText(mkText("四、后续计划", 14, true, elements.HAlignLeft, color.RGBA{30, 80, 160, 255}))
	plans := asRows(data["plans"])
	if len(plans) == 0 {
		plans = []map[string]interface{}{
			{"item": "推进 XXX 系统上线，按计划完成灰度发布。"},
			{"item": "完成 XXX 模块的重构任务。"},
			{"item": "组织一次季度复盘会议。"},
		}
	}
	for i, it := range plans {
		e.AddText(mkText(fmt.Sprintf("%d. %s", i+1, sval(it, "item", fmt.Sprintf("%v", it["value"]))), 11, false, elements.HAlignLeft))
	}

	return e.Output()
}

// ----------------- CERTIFICATE -----------------
func renderCertificateStream(fm *fonts.Manager, data map[string]interface{}) ([]byte, error) {
	opt := elements.DefaultPageOption()
	opt.Orientation = "landscape"
	e := layout.NewEngine(fm, opt)

	e.Ln(20)
	e.AddText(mkText("证 书", 36, true, elements.HAlignCenter, color.RGBA{180, 120, 30, 255}))
	e.Ln(10)
	e.AddText(mkText("CERTIFICATE", 14, false, elements.HAlignCenter, color.RGBA{150, 150, 150, 255}))
	e.Ln(15)

	holder := sval(data, "holder", "张三")
	e.AddText(mkText(fmt.Sprintf("兹证明  %s", holder), 18, true, elements.HAlignCenter))
	e.Ln(6)

	body := sval(data, "body", "已完成规定课程学习并通过考核，特发此证。")
	e.AddText(mkText(body, 13, false, elements.HAlignCenter))
	e.Ln(10)

	e.AddText(mkText(fmt.Sprintf("证书编号: %s", sval(data, "cert_no", "CERT-"+time.Now().Format("20060102-0001"))), 11, false, elements.HAlignCenter))
	e.AddText(mkText(fmt.Sprintf("颁发日期: %s", sval(data, "date", time.Now().Format("2006-01-02"))), 11, false, elements.HAlignCenter))
	e.Ln(15)

	e.AddText(mkText(fmt.Sprintf("颁发机构: %s", sval(data, "issuer", "某某认证中心")), 12, true, elements.HAlignCenter))

	return e.Output()
}

// ----------------- BUSINESS CARD -----------------
func renderBusinessCardStream(fm *fonts.Manager, data map[string]interface{}) ([]byte, error) {
	opt := elements.DefaultPageOption()
	opt.PageWidthMM = [2]float64{90, 54}
	opt.MarginsMM = [4]float64{6, 6, 6, 6}
	e := layout.NewEngine(fm, opt)

	e.Ln(3)
	e.AddText(mkText(sval(data, "name", "张三"), 18, true, elements.HAlignLeft))
	e.AddText(mkText(sval(data, "title", "高级工程师 / Senior Engineer"), 10, false, elements.HAlignLeft, color.RGBA{80, 80, 80, 255}))
	e.Ln(3)
	e.AddText(mkText(sval(data, "company", "某某科技有限公司"), 12, true, elements.HAlignLeft, color.RGBA{30, 80, 160, 255}))
	e.Ln(4)

	contact := fmt.Sprintf("手机: %s\n邮箱: %s\n地址: %s",
		sval(data, "phone", "138-0000-0000"),
		sval(data, "email", "zhangsan@example.com"),
		sval(data, "address", "北京市朝阳区"))
	e.AddText(mkText(contact, 9, false, elements.HAlignLeft))

	return e.Output()
}

// ----------------- MEETING MINUTES -----------------
func renderMeetingMinutesStream(fm *fonts.Manager, data map[string]interface{}) ([]byte, error) {
	e := newStreamEngine(fm)
	e.SetFooter(func(p, t int) interface{} { return fmt.Sprintf("第 %d / %d 页", p, t) })

	e.AddText(mkText("会 议 纪 要", 20, true, elements.HAlignCenter))
	e.Ln(4)

	info := fmt.Sprintf(`时间: %s
地点: %s
主持人: %s
参会人: %s`,
		sval(data, "date", time.Now().Format("2006-01-02 15:04")),
		sval(data, "location", "会议室 A"),
		sval(data, "host", "主持人"),
		sval(data, "attendees", "张三、李四、王五"))
	e.AddText(mkText(info, 11, false, elements.HAlignLeft))
	e.Ln(4)

	e.AddText(mkText("一、议题", 14, true, elements.HAlignLeft, color.RGBA{30, 80, 160, 255}))
	e.AddText(mkText(sval(data, "topic", "项目进度同步与问题讨论"), 11, false, elements.HAlignLeft))
	e.Ln(3)

	e.AddText(mkText("二、讨论内容", 14, true, elements.HAlignLeft, color.RGBA{30, 80, 160, 255}))
	discussions := asRows(data["discussions"])
	if len(discussions) == 0 {
		discussions = []map[string]interface{}{
			{"speaker": "张三", "content": "汇报了当前模块开发进度，整体完成度 80%。"},
			{"speaker": "李四", "content": "提出了接口联调中的问题，建议提前进行联调。"},
			{"speaker": "王五", "content": "确认了测试排期，下周一开始第一轮测试。"},
		}
	}
	for i, d := range discussions {
		e.AddText(mkText(fmt.Sprintf("%d. %s:", i+1, sval(d, "speaker", "")), 11, true, elements.HAlignLeft))
		e.AddText(mkText(sval(d, "content", ""), 11, false, elements.HAlignLeft))
		e.Ln(1)
	}
	e.Ln(3)

	e.AddText(mkText("三、决议事项", 14, true, elements.HAlignLeft, color.RGBA{30, 80, 160, 255}))
	decisions := asRows(data["decisions"])
	if len(decisions) == 0 {
		decisions = []map[string]interface{}{
			{"action": "下周一启动接口联调。", "owner": "张三", "deadline": "本周五前提供接口文档。"},
			{"action": "测试按计划进行。", "owner": "王五", "deadline": "下周一下午开始。"},
		}
	}
	headers := []string{"序号", "事项", "责任人", "时限"}
	widths := []float64{14, 80, 30, 40}
	rows := [][]string{}
	for i, d := range decisions {
		rows = append(rows, []string{
			fmt.Sprintf("%d", i+1),
			sval(d, "action", sval(d, "item", "-")),
			sval(d, "owner", "-"),
			sval(d, "deadline", "-"),
		})
	}
	e.AddTable(mkTable(headers, rows, widths))
	e.Ln(4)

	e.AddText(mkText(fmt.Sprintf("记录人: %s", sval(data, "recorder", "记录人")), 11, false, elements.HAlignLeft))

	return e.Output()
}

// ----------------- RECEIPT -----------------
func renderReceiptStream(fm *fonts.Manager, data map[string]interface{}) ([]byte, error) {
	e := newStreamEngine(fm)
	opt := elements.DefaultPageOption()
	opt.PageWidthMM = [2]float64{140, 180}
	opt.MarginsMM = [4]float64{10, 10, 10, 10}
	e = layout.NewEngine(fm, opt)

	e.AddText(mkText("收 据", 22, true, elements.HAlignCenter))
	e.AddText(mkText(fmt.Sprintf("编号: %s", sval(data, "receipt_no", "RCPT-"+time.Now().Format("20060102-001"))), 10, false, elements.HAlignCenter, color.RGBA{100, 100, 100, 255}))
	e.Ln(4)

	e.AddText(mkText(fmt.Sprintf("日期: %s", sval(data, "date", time.Now().Format("2006-01-02"))), 11, false, elements.HAlignLeft))
	e.AddText(mkText(fmt.Sprintf("付款人: %s", sval(data, "payer", "某某公司/个人")), 11, false, elements.HAlignLeft))
	e.Ln(3)

	amount := 0.0
	if a, ok := data["amount"].(float64); ok {
		amount = a
	} else if amount == 0 {
		amount = 500
	}
	e.AddText(mkText(fmt.Sprintf("今收到: 人民币 %.2f 元   (大写: %s)", amount, toChineseAmount(amount)), 12, true, elements.HAlignLeft))
	e.Ln(2)

	reason := sval(data, "reason", "咨询服务费")
	e.AddText(mkText(fmt.Sprintf("事由: %s", reason), 11, false, elements.HAlignLeft))
	e.Ln(15)

	e.AddText(mkText(fmt.Sprintf("收款人: %s                     付款人: %s",
		sval(data, "receiver", "____________"),
		sval(data, "payer_sign", "____________")), 11, false, elements.HAlignLeft))

	return e.Output()
}

// ----------------- QUOTATION -----------------
func renderQuotationStream(fm *fonts.Manager, data map[string]interface{}) ([]byte, error) {
	e := newStreamEngine(fm)
	e.SetFooter(func(p, t int) interface{} { return fmt.Sprintf("第 %d / %d 页", p, t) })

	e.AddText(mkText("报 价 单", 22, true, elements.HAlignCenter, color.RGBA{30, 80, 160, 255}))
	e.AddText(mkText(fmt.Sprintf("报价单号: %s    日期: %s    有效期至: %s",
		sval(data, "quote_no", "Q-"+time.Now().Format("20060102-001")),
		sval(data, "date", time.Now().Format("2006-01-02")),
		sval(data, "valid_until", time.Now().AddDate(0, 1, 0).Format("2006-01-02"))), 10, false, elements.HAlignCenter))
	e.Ln(4)

	e.AddText(mkText(fmt.Sprintf("客户: %s\n联系人: %s    电话: %s",
		sval(data, "customer", "客户名称"),
		sval(data, "contact", ""),
		sval(data, "phone", "")), 11, false, elements.HAlignLeft))
	e.Ln(4)

	headers := []string{"序号", "产品/服务", "规格型号", "数量", "单价", "小计"}
	widths := []float64{14, 55, 30, 18, 25, 25}
	rows := [][]string{}
	items := asRows(data["items"])
	total := 0.0
	for i, it := range items {
		qty, _ := it["quantity"].(float64)
		if qty == 0 {
			qty = 1
		}
		price, _ := it["price"].(float64)
		subtotal := qty * price
		if subtotal == 0 {
			if a, ok := it["subtotal"].(float64); ok {
				subtotal = a
			}
		}
		total += subtotal
		rows = append(rows, []string{
			fmt.Sprintf("%d", i+1),
			sval(it, "name", "-"),
			sval(it, "spec", "-"),
			fmt.Sprintf("%g", qty),
			fmt.Sprintf("%.2f", price),
			fmt.Sprintf("%.2f", subtotal),
		})
	}
	if len(rows) == 0 {
		rows = append(rows, []string{"1", "咨询服务", "标准套餐", "1", "8000.00", "8000.00"})
		total = 8000
	}
	e.AddTable(mkTable(headers, rows, widths))
	e.Ln(3)

	e.AddText(mkText(fmt.Sprintf("合计: ¥ %.2f  (大写: %s)", total, toChineseAmount(total)), 12, true, elements.HAlignRight))
	e.Ln(4)

	remarks := sval(data, "remarks", "以上报价含 13% 增值税，最终以合同为准。")
	e.AddText(mkText(fmt.Sprintf("备注: %s", remarks), 10, false, elements.HAlignLeft))
	e.Ln(8)
	e.AddText(mkText(fmt.Sprintf("报价方: %s                     客户确认: ____________", sval(data, "issuer", "某某公司")), 11, false, elements.HAlignLeft))

	return e.Output()
}

// ----------------- DELIVERY ORDER -----------------
func renderDeliveryOrderStream(fm *fonts.Manager, data map[string]interface{}) ([]byte, error) {
	e := newStreamEngine(fm)
	e.SetFooter(func(p, t int) interface{} { return fmt.Sprintf("第 %d / %d 页", p, t) })

	e.AddText(mkText("送 货 单", 22, true, elements.HAlignCenter, color.RGBA{40, 100, 40, 255}))
	e.Ln(3)

	e.AddText(mkText(fmt.Sprintf(`单号: %s    日期: %s
收货方: %s
送货地址: %s
联系方式: %s`,
		sval(data, "order_no", "DO-"+time.Now().Format("20060102-001")),
		sval(data, "date", time.Now().Format("2006-01-02")),
		sval(data, "receiver", "收货方"),
		sval(data, "address", "收货地址"),
		sval(data, "phone", "")), 11, false, elements.HAlignLeft))
	e.Ln(3)

	headers := []string{"序号", "品名", "规格", "单位", "数量", "备注"}
	widths := []float64{14, 50, 28, 18, 18, 34}
	rows := [][]string{}
	items := asRows(data["items"])
	for i, it := range items {
		qty, _ := it["quantity"].(float64)
		if qty == 0 {
			qty = 1
		}
		rows = append(rows, []string{
			fmt.Sprintf("%d", i+1),
			sval(it, "name", "-"),
			sval(it, "spec", "-"),
			sval(it, "unit", "件"),
			fmt.Sprintf("%g", qty),
			sval(it, "remark", ""),
		})
	}
	if len(rows) == 0 {
		rows = append(rows, []string{"1", "办公设备", "标准", "台", "2", "小心轻放"})
	}
	e.AddTable(mkTable(headers, rows, widths))
	e.Ln(8)

	e.AddText(mkText(fmt.Sprintf(`送货人: ____________    日期: ____________
收货人签收: ____________    日期: ____________

(盖章有效)
`), 11, false, elements.HAlignLeft))

	return e.Output()
}
