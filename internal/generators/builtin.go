package generators

import (
	"fmt"
	"strings"
)

type BuiltinTemplate struct {
	ID          string
	Name        string
	Category    string
	Description string
	Schema      map[string]interface{}
	HTML        string
}

var builtinTemplates = map[string]*BuiltinTemplate{}

func init() {
	registerBuiltin(invoiceTemplate())
	registerBuiltin(contractTemplate())
	registerBuiltin(resumeTemplate())
	registerBuiltin(reportTemplate())
	registerBuiltin(certificateTemplate())
	registerBuiltin(businessCardTemplate())
	registerBuiltin(meetingMinutesTemplate())
	registerBuiltin(receiptTemplate())
	registerBuiltin(quotationTemplate())
	registerBuiltin(deliveryOrderTemplate())
}

func registerBuiltin(t *BuiltinTemplate) {
	builtinTemplates[t.ID] = t
}

func selectBuiltinTemplate(id string) *BuiltinTemplate {
	return builtinTemplates[id]
}

func ListBuiltinTemplates() []map[string]interface{} {
	out := make([]map[string]interface{}, 0, len(builtinTemplates))
	for _, t := range builtinTemplates {
		out = append(out, map[string]interface{}{
			"id":          t.ID,
			"name":        t.Name,
			"category":    t.Category,
			"description": t.Description,
			"schema":      t.Schema,
		})
	}
	return out
}

func (t *BuiltinTemplate) Render(data map[string]interface{}) (string, error) {
	result := t.HTML
	for k, v := range data {
		placeholder := fmt.Sprintf("{{%s}}", k)
		result = strings.ReplaceAll(result, placeholder, fmt.Sprintf("%v", v))
	}
	return result, nil
}

func invoiceTemplate() *BuiltinTemplate {
	return &BuiltinTemplate{
		ID:          "invoice",
		Name:        "增值税发票",
		Category:    "finance",
		Description: "标准商业发票模板，支持商品明细、税率、合计等",
		Schema: map[string]interface{}{
			"invoice_no":   "string",
			"invoice_date": "string",
			"seller": map[string]interface{}{
				"name":    "string",
				"tax_id":  "string",
				"address": "string",
				"phone":   "string",
				"bank":    "string",
			},
			"buyer": map[string]interface{}{
				"name":   "string",
				"tax_id": "string",
			},
			"items": []interface{}{},
			"tax_rate":      "number",
			"total_amount":  "number",
			"tax_amount":    "number",
			"grand_total":   "number",
		},
		HTML: `<!DOCTYPE html><html><head><meta charset="UTF-8"><title>发票</title>
<style>
body{font-family:SimSun,serif;padding:30px;color:#333}
.header{text-align:center;margin-bottom:30px}
.header h1{font-size:28px;margin:0;letter-spacing:8px;color:#c00}
.invoice-info{display:flex;justify-content:space-between;margin-bottom:20px;padding:10px;background:#f9f9f9}
.party{margin:15px 0}
.party h3{border-bottom:2px solid #333;padding-bottom:5px;margin:0 0 10px;font-size:14px}
table{width:100%;border-collapse:collapse;margin:20px 0}
th,td{border:1px solid #999;padding:8px 10px;text-align:center;font-size:12px}
th{background:#f0f0f0;font-weight:bold}
.total-row{background:#fffbe6;font-weight:bold}
.right{text-align:right!important}
.amount{font-weight:bold;color:#c00;font-size:18px}
.footer{margin-top:40px;display:flex;justify-content:space-between}
.sign-area{width:30%;text-align:center;border-top:1px solid #333;padding-top:5px;margin-top:30px}
</style></head><body>
<div class="header"><h1>增值税普通发票</h1></div>
<div class="invoice-info">
<span>发票号码：{{invoice_no}}</span>
<span>开票日期：{{invoice_date}}</span>
</div>
<div class="party">
<h3>购方信息</h3>
<p>名称：{{buyer.name}}<br>纳税人识别号：{{buyer.tax_id}}</p>
</div>
<table>
<thead><tr>
<th style="width:8%">序号</th><th>商品名称</th><th style="width:10%">规格</th>
<th style="width:8%">单位</th><th style="width:8%">数量</th>
<th style="width:12%">单价</th><th style="width:12%">金额</th><th style="width:8%">税率</th><th style="width:12%">税额</th>
</tr></thead>
<tbody>
<tr><td>1</td><td>商品示例</td><td>-</td><td>件</td><td>1</td><td class="right">100.00</td><td class="right">100.00</td><td>13%</td><td class="right">13.00</td></tr>
</tbody>
<tfoot>
<tr class="total-row"><td colspan="6">合计</td>
<td class="right">{{total_amount}}</td><td>-</td><td class="right">{{tax_amount}}</td></tr>
<tr class="total-row"><td colspan="8">价税合计（大写）</td><td class="amount">{{grand_total}}</td></tr>
</tfoot>
</table>
<div class="party">
<h3>销方信息</h3>
<p>名称：{{seller.name}}<br>纳税人识别号：{{seller.tax_id}}<br>
地址：{{seller.address}}<br>电话：{{seller.phone}}<br>
开户行：{{seller.bank}}</p>
</div>
<div class="footer">
<div class="sign-area">收款人</div>
<div class="sign-area">复核</div>
<div class="sign-area">开票人</div>
</div>
</body></html>`,
	}
}

func contractTemplate() *BuiltinTemplate {
	return &BuiltinTemplate{
		ID:          "contract",
		Name:        "商业合同",
		Category:    "legal",
		Description: "标准商业合同模板，支持甲乙双方信息、条款、签章",
		Schema: map[string]interface{}{
			"contract_no": "string",
			"title":       "string",
			"party_a": map[string]interface{}{
				"name":     "string",
				"rep":      "string",
				"address":  "string",
				"contact":  "string",
			},
			"party_b": map[string]interface{}{
				"name":     "string",
				"rep":      "string",
				"address":  "string",
				"contact":  "string",
			},
			"amount":      "string",
			"sign_date":   "string",
			"term":        "string",
		},
		HTML: `<!DOCTYPE html><html><head><meta charset="UTF-8"><title>合同</title>
<style>
body{font-family:SimSun,serif;padding:40px 50px;line-height:2;color:#222}
.title{text-align:center;font-size:26px;font-weight:bold;letter-spacing:6px;margin-bottom:10px}
.subtitle{text-align:center;font-size:14px;color:#666;margin-bottom:30px}
.contract-no{text-align:right;margin-bottom:20px;color:#666}
.party-block{margin:20px 0;padding:15px;background:#fafafa;border-left:3px solid #0066cc}
.party-label{font-weight:bold;color:#0066cc}
.clause{margin:25px 0}
.clause h4{margin:0 0 10px;color:#0066cc}
.clause p{margin:5px 0;text-indent:2em}
.sign-area{margin-top:60px;display:flex;justify-content:space-between}
.sign-box{width:40%}
.sign-label{margin-bottom:40px}
.sign-line{border-top:1px solid #333;padding-top:5px;text-align:center}
.sign-date{text-align:right;margin-top:30px;color:#666}
</style></head><body>
<div class="contract-no">合同编号：{{contract_no}}</div>
<div class="title">{{title}}</div>
<div class="subtitle">CONTRACT AGREEMENT</div>
<p>甲方（{{party_a.name}}）与乙方（{{party_b.name}}）本着平等互利、协商一致的原则，达成如下协议：</p>
<div class="party-block">
<div class="party-label">甲方（发包方）：</div>
<p>单位名称：{{party_a.name}}<br>
法定代表人：{{party_a.rep}}<br>
地址：{{party_a.address}}<br>
联系方式：{{party_a.contact}}</p>
</div>
<div class="party-block">
<div class="party-label">乙方（承包方）：</div>
<p>单位名称：{{party_b.name}}<br>
法定代表人：{{party_b.rep}}<br>
地址：{{party_b.address}}<br>
联系方式：{{party_b.contact}}</p>
</div>
<div class="clause"><h4>第一条 合同标的</h4>
<p>根据双方协商，乙方按照合同约定向甲方提供相应服务，具体内容见附件。</p></div>
<div class="clause"><h4>第二条 合同金额</h4>
<p>本合同总金额为人民币：<strong>{{amount}}</strong>（大写）。</p></div>
<div class="clause"><h4>第三条 合同期限</h4>
<p>本合同自签订之日起生效，有效期为{{term}}。</p></div>
<div class="clause"><h4>第四条 付款方式</h4>
<p>甲方应按照约定的进度向乙方支付款项，具体支付节点双方另行约定。</p></div>
<div class="clause"><h4>第五条 违约责任</h4>
<p>任何一方违反本合同约定，应承担相应的违约责任，并赔偿对方因此造成的损失。</p></div>
<div class="clause"><h4>第六条 争议解决</h4>
<p>因本合同产生的争议，双方应友好协商解决；协商不成的，任何一方均可向有管辖权的人民法院提起诉讼。</p></div>
<div class="sign-area">
<div class="sign-box">
<div class="sign-label">甲方：{{party_a.name}}</div>
<div class="sign-line">（盖章）</div>
</div>
<div class="sign-box">
<div class="sign-label">乙方：{{party_b.name}}</div>
<div class="sign-line">（盖章）</div>
</div>
</div>
<div class="sign-date">签订日期：{{sign_date}}</div>
</body></html>`,
	}
}

func resumeTemplate() *BuiltinTemplate {
	return &BuiltinTemplate{
		ID:          "resume",
		Name:        "个人简历",
		Category:    "hr",
		Description: "现代化个人简历模板",
		Schema: map[string]interface{}{
			"name":    "string",
			"title":   "string",
			"phone":   "string",
			"email":   "string",
			"address": "string",
			"summary": "string",
			"skills":  []string{},
			"experience": []interface{}{},
			"education": []interface{}{},
		},
		HTML: `<!DOCTYPE html><html><head><meta charset="UTF-8"><title>简历</title>
<style>
body{font-family:"Microsoft YaHei",sans-serif;padding:30px;color:#333;line-height:1.6}
.header{border-bottom:3px solid #2c3e50;padding-bottom:20px;margin-bottom:25px;display:flex;justify-content:space-between}
.person h1{margin:0;font-size:30px;color:#2c3e50}
.person .title{color:#3498db;font-size:16px;margin-top:5px}
.contact{text-align:right;color:#666;font-size:13px}
.section{margin:20px 0}
.section h2{color:#2c3e50;border-left:4px solid #3498db;padding-left:10px;margin:0 0 15px;font-size:18px}
.item{margin-bottom:15px;padding-left:10px}
.item-header{display:flex;justify-content:space-between;font-weight:bold;color:#2c3e50}
.item-sub{color:#3498db;font-size:13px;margin:3px 0}
.skills{display:flex;flex-wrap:wrap;gap:8px}
.skill-tag{background:#ecf0f1;padding:5px 12px;border-radius:3px;font-size:13px;color:#2c3e50}
.summary{background:#ecf0f1;padding:15px;border-radius:4px;font-size:14px}
</style></head><body>
<div class="header">
<div class="person"><h1>{{name}}</h1><div class="title">{{title}}</div></div>
<div class="contact">{{phone}}<br>{{email}}<br>{{address}}</div>
</div>
<div class="section"><h2>个人简介</h2>
<div class="summary">{{summary}}</div></div>
<div class="section"><h2>专业技能</h2>
<div class="skills">
<span class="skill-tag">Go</span><span class="skill-tag">Python</span>
<span class="skill-tag">JavaScript</span><span class="skill-tag">MySQL</span>
<span class="skill-tag">Redis</span><span class="skill-tag">Docker</span>
</div></div>
<div class="section"><h2>工作经历</h2>
<div class="item">
<div class="item-header"><span>高级工程师 | 某科技公司</span><span>2021.06 - 至今</span></div>
<div class="item-sub">负责核心系统架构设计与开发</div>
<p>负责主要产品的后端架构设计和核心功能开发，优化系统性能，支持高并发访问。</p>
</div>
<div class="item">
<div class="item-header"><span>工程师 | 某互联网公司</span><span>2019.03 - 2021.05</span></div>
<div class="item-sub">参与多个业务系统开发</div>
<p>参与电商平台核心模块的开发，完成订单系统重构，提升系统吞吐量 50%。</p>
</div></div>
<div class="section"><h2>教育经历</h2>
<div class="item">
<div class="item-header"><span>计算机科学与技术 | 某知名大学</span><span>2015.09 - 2019.06</span></div>
<div class="item-sub">本科 / 学士学位</div>
</div></div>
</body></html>`,
	}
}

func reportTemplate() *BuiltinTemplate {
	return &BuiltinTemplate{
		ID:          "report",
		Name:        "工作汇报",
		Category:    "business",
		Description: "周报月报工作报告模板",
		Schema: map[string]interface{}{
			"title":      "string",
			"author":     "string",
			"dept":       "string",
			"date":       "string",
			"period":     "string",
			"completed":  []string{},
			"progress":   []string{},
			"problems":   []string{},
			"next_plan":  []string{},
		},
		HTML: `<!DOCTYPE html><html><head><meta charset="UTF-8"><title>工作汇报</title>
<style>
body{font-family:"Microsoft YaHei",sans-serif;padding:30px;color:#333}
.report-header{background:linear-gradient(135deg,#667eea,#764ba2);color:#fff;padding:25px;border-radius:8px;margin-bottom:25px}
.report-header h1{margin:0;font-size:24px}
.meta{color:rgba(255,255,255,0.9);margin-top:8px;font-size:13px}
.section{margin:20px 0;padding:15px 20px;background:#f9fafb;border-radius:6px}
.section h2{margin:0 0 12px;color:#4a5568;font-size:17px;border-bottom:2px solid #667eea;padding-bottom:8px;display:inline-block}
.completed h2{border-color:#48bb78}
.in-progress h2{border-color:#ed8936}
.problems h2{border-color:#f56565}
.next-plan h2{border-color:#4299e1}
ul{margin:0;padding-left:20px}
li{margin:8px 0;line-height:1.7}
.badge{display:inline-block;padding:2px 10px;border-radius:10px;font-size:12px;margin-left:8px}
.badge-done{background:#c6f6d5;color:#22543d}
.badge-doing{background:#feebc8;color:#744210}
.badge-risk{background:#fed7d7;color:#742a2a}
</style></head><body>
<div class="report-header">
<h1>{{title}}</h1>
<div class="meta">
报告人：{{author}} &nbsp;|&nbsp; 部门：{{dept}} &nbsp;|&nbsp;
周期：{{period}} &nbsp;|&nbsp; 日期：{{date}}
</div></div>
<div class="section completed">
<h2>✅ 本周完成 <span class="badge badge-done">已完成</span></h2>
<ul>
<li>完成核心模块 A 开发和单元测试，覆盖率达到 85%</li>
<li>修复线上 BUG 3 个，优化页面加载速度 40%</li>
<li>完成需求评审 2 次，输出技术方案文档</li>
</ul></div>
<div class="section in-progress">
<h2>🔄 进行中 <span class="badge badge-doing">进行中</span></h2>
<ul>
<li>数据同步服务迁移（完成度 60%）</li>
<li>新功能接口开发和联调（完成度 30%）</li>
</ul></div>
<div class="section problems">
<h2>⚠️ 风险与问题 <span class="badge badge-risk">需关注</span></h2>
<ul>
<li>第三方接口响应不稳定，已沟通协调中</li>
<li>测试环境资源不足，申请扩容中</li>
</ul></div>
<div class="section next-plan">
<h2>📋 下周计划</h2>
<ul>
<li>完成数据同步服务剩余 40% 工作</li>
<li>完成新功能接口开发，进入测试阶段</li>
<li>完成季度复盘和总结文档</li>
</ul></div>
</body></html>`,
	}
}

func certificateTemplate() *BuiltinTemplate {
	return &BuiltinTemplate{
		ID:          "certificate",
		Name:        "荣誉证书",
		Category:    "certificate",
		Description: "获奖证书、结业证书模板",
		Schema: map[string]interface{}{
			"title":       "string",
			"recipient":   "string",
			"content":     "string",
			"issuer":      "string",
			"issue_date":  "string",
			"cert_no":     "string",
		},
		HTML: `<!DOCTYPE html><html><head><meta charset="UTF-8"><title>证书</title>
<style>
body{font-family:"KaiTi","楷体",serif;padding:60px;background:linear-gradient(135deg,#fff8e1,#ffe0b2)}
.cert{background:#fff;padding:50px;border:15px double #b8860b;min-height:600px;position:relative}
.cert::before{content:"";position:absolute;top:20px;left:20px;right:20px;bottom:20px;border:2px solid #daa520;pointer-events:none}
.cert-title{text-align:center;margin:40px 0 20px}
.cert-title h1{font-size:52px;color:#b8860b;margin:0;letter-spacing:16px;font-weight:bold}
.cert-sub{text-align:center;color:#8b4513;font-size:18px;letter-spacing:6px;margin-bottom:40px}
.name{font-size:48px;color:#c00;font-weight:bold;text-align:center;margin:30px 0;border-bottom:3px solid #333;padding-bottom:10px;display:inline-block}
.center{text-align:center}
.content{font-size:20px;line-height:2.5;margin:40px 50px;color:#333;text-indent:2em}
.seal-area{margin-top:60px;display:flex;justify-content:space-between;padding:0 50px}
.issuer{text-align:right}
.issuer .name2{font-size:18px;font-weight:bold;color:#b8860b}
.issuer .date{color:#666;margin-top:10px;font-size:14px}
.seal{width:120px;height:120px;border:4px solid #c00;border-radius:50%;display:flex;align-items:center;justify-content:center;color:#c00;font-size:14px;transform:rotate(-15deg);opacity:0.8}
.cert-no{position:absolute;bottom:40px;left:50px;color:#999;font-size:12px}
</style></head><body>
<div class="cert">
<div class="cert-no">编号：{{cert_no}}</div>
<div class="cert-title"><h1>{{title}}</h1></div>
<div class="cert-sub">HONORARY CERTIFICATE</div>
<div class="center"><div class="name">{{recipient}}</div></div>
<div class="content">{{content}}</div>
<div class="seal-area">
<div class="seal">{{issuer}}<br>公章</div>
<div class="issuer">
<div class="name2">颁发单位：{{issuer}}</div>
<div class="date">{{issue_date}}</div>
</div></div>
</div></body></html>`,
	}
}

func businessCardTemplate() *BuiltinTemplate {
	return &BuiltinTemplate{
		ID:          "business_card",
		Name:        "商务名片",
		Category:    "hr",
		Description: "标准商务名片模板",
		Schema: map[string]interface{}{
			"name":     "string",
			"title":    "string",
			"company":  "string",
			"phone":    "string",
			"email":    "string",
			"address":  "string",
			"website":  "string",
		},
		HTML: `<!DOCTYPE html><html><head><meta charset="UTF-8"><title>名片</title>
<style>
body{padding:50px;background:#f0f0f0}
.card{width:450px;height:270px;background:#fff;border-radius:8px;box-shadow:0 4px 20px rgba(0,0,0,0.1);padding:30px;display:flex;flex-direction:column;justify-content:space-between;background:linear-gradient(135deg,#ffffff 0%,#f8f9fa 100%)}
.top{display:flex;align-items:center}
.logo{width:60px;height:60px;background:linear-gradient(135deg,#667eea,#764ba2);border-radius:12px;display:flex;align-items:center;justify-content:center;color:#fff;font-size:24px;font-weight:bold;margin-right:15px}
.person .name{font-size:28px;font-weight:bold;color:#2d3748;margin:0}
.person .title{color:#667eea;font-size:14px;margin-top:4px}
.person .company{color:#718096;font-size:13px;margin-top:2px}
.bottom{display:grid;grid-template-columns:1fr 1fr;gap:10px}
.info{display:flex;align-items:center;font-size:12px;color:#4a5568}
.info .label{color:#a0aec0;margin-right:6px}
.accent{position:absolute;width:4px;height:100%;background:linear-gradient(180deg,#667eea,#764ba2);left:0;top:0;border-radius:8px 0 0 8px}
.card{position:relative;box-sizing:border-box}
</style></head><body>
<div class="card">
<div class="accent"></div>
<div class="top">
<div class="logo">{{company}}</div>
<div class="person">
<div class="name">{{name}}</div>
<div class="title">{{title}}</div>
<div class="company">{{company}}</div>
</div></div>
<div class="bottom">
<div class="info"><span class="label">📱</span>{{phone}}</div>
<div class="info"><span class="label">✉️</span>{{email}}</div>
<div class="info"><span class="label">🌐</span>{{website}}</div>
<div class="info"><span class="label">📍</span>{{address}}</div>
</div></div>
</body></html>`,
	}
}

func meetingMinutesTemplate() *BuiltinTemplate {
	return &BuiltinTemplate{
		ID:          "meeting_minutes",
		Name:        "会议纪要",
		Category:    "business",
		Description: "会议纪要记录模板",
		Schema: map[string]interface{}{
			"title":     "string",
			"date":      "string",
			"time":      "string",
			"location":  "string",
			"host":      "string",
			"attendees": []string{},
			"topics":    []interface{}{},
			"decisions": []interface{}{},
			"actions":   []interface{}{},
		},
		HTML: `<!DOCTYPE html><html><head><meta charset="UTF-8"><title>会议纪要</title>
<style>
body{font-family:"Microsoft YaHei",sans-serif;padding:30px;color:#2d3748;line-height:1.8}
h1{color:#2b6cb0;border-bottom:3px solid #2b6cb0;padding-bottom:10px}
.meta-grid{display:grid;grid-template-columns:repeat(2,1fr);gap:10px;background:#ebf8ff;padding:15px;border-radius:6px;margin:15px 0}
.meta-item{font-size:14px}
.meta-label{color:#4a5568;font-weight:bold;margin-right:8px}
.section-title{color:#2b6cb0;font-size:17px;border-left:4px solid #2b6cb0;padding-left:10px;margin:25px 0 15px}
table{width:100%;border-collapse:collapse;font-size:14px}
th{background:#2b6cb0;color:#fff;padding:10px;text-align:left}
td{border-bottom:1px solid #e2e8f0;padding:10px}
tr:hover{background:#f7fafc}
.status{padding:3px 8px;border-radius:3px;font-size:12px}
.status-todo{background:#fed7d7;color:#742a2a}
.status-doing{background:#feebc8;color:#744210}
.status-done{background:#c6f6d5;color:#22543d}
</style></head><body>
<h1>📋 {{title}}</h1>
<div class="meta-grid">
<div class="meta-item"><span class="meta-label">📅 日期：</span>{{date}}</div>
<div class="meta-item"><span class="meta-label">⏰ 时间：</span>{{time}}</div>
<div class="meta-item"><span class="meta-label">📍 地点：</span>{{location}}</div>
<div class="meta-item"><span class="meta-label">👤 主持：</span>{{host}}</div>
</div>
<div class="section-title">👥 参会人员</div>
<p>张三、李四、王五、赵六、钱七</p>
<div class="section-title">📝 议题讨论</div>
<table>
<thead><tr><th style="width:10%">序号</th><th style="width:30%">议题</th><th>讨论内容</th></tr></thead>
<tbody>
<tr><td>1</td><td>Q2 产品规划</td><td>讨论了下季度的产品功能优先级</td></tr>
<tr><td>2</td><td>技术架构升级</td><td>确定了技术升级的时间线和资源投入</td></tr>
</tbody></table>
<div class="section-title">✅ 会议决议</div>
<ol>
<li>Q2 重点功能：用户中心重构、数据大屏 V2 版本</li>
<li>技术升级分三阶段进行，6 月底前完成</li>
<li>每周同步进度，由技术负责人牵头</li>
</ol>
<div class="section-title">📌 待办事项</div>
<table>
<thead><tr><th>事项</th><th>负责人</th><th>截止时间</th><th>状态</th></tr></thead>
<tbody>
<tr><td>输出产品需求文档</td><td>张三</td><td>本周五</td><td><span class="status status-todo">待开始</span></td></tr>
<tr><td>技术方案评审</td><td>李四</td><td>下周一</td><td><span class="status status-doing">进行中</span></td></tr>
<tr><td>资源协调确认</td><td>王五</td><td>本周三</td><td><span class="status status-done">已完成</span></td></tr>
</tbody></table>
</body></html>`,
	}
}

func receiptTemplate() *BuiltinTemplate {
	return &BuiltinTemplate{
		ID:          "receipt",
		Name:        "收款收据",
		Category:    "finance",
		Description: "收款收据模板",
		Schema: map[string]interface{}{
			"receipt_no": "string",
			"date":       "string",
			"payer":      "string",
			"payee":      "string",
			"amount":     "number",
			"amount_cn":  "string",
			"reason":     "string",
			"method":     "string",
		},
		HTML: `<!DOCTYPE html><html><head><meta charset="UTF-8"><title>收据</title>
<style>
body{font-family:SimSun,serif;padding:40px}
.receipt{border:2px solid #333;padding:40px;max-width:700px;margin:0 auto;background:#fffef5}
.title{text-align:center;font-size:36px;font-weight:bold;letter-spacing:20px;margin-bottom:20px;color:#333}
.no{text-align:right;font-size:14px;color:#666;margin-bottom:20px}
.row{display:flex;padding:8px 0;border-bottom:1px dashed #ccc;font-size:15px}
.row .label{width:120px;font-weight:bold;color:#333}
.row .value{flex:1}
.amount-big{text-align:center;margin:30px 0;padding:20px;background:#fff9c4;border:2px solid #fdd835}
.amount-big .num{font-size:32px;color:#c62828;font-weight:bold;font-family:Arial}
.sign-row{display:flex;justify-content:space-between;margin-top:50px}
.sign{width:150px;text-align:center}
.sign-label{margin-bottom:30px;font-size:14px;color:#666}
.sign-line{border-top:1px solid #333;padding-top:5px}
.stamp{width:100px;height:100px;border:3px solid #c62828;border-radius:50%;display:flex;align-items:center;justify-content:center;color:#c62828;font-size:12px;transform:rotate(-20deg);opacity:0.8;margin:0 auto}
</style></head><body>
<div class="receipt">
<div class="no">收据编号：{{receipt_no}}</div>
<div class="title">收 款 收 据</div>
<div class="row"><div class="label">交 款 人</div><div class="value">{{payer}}</div></div>
<div class="row"><div class="label">收款日期</div><div class="value">{{date}}</div></div>
<div class="row"><div class="label">收款事由</div><div class="value">{{reason}}</div></div>
<div class="row"><div class="label">付款方式</div><div class="value">{{method}}</div></div>
<div class="amount-big">
<div style="font-size:14px;color:#666">收款金额（大写）：{{amount_cn}}</div>
<div class="num">¥ {{amount}}</div>
</div>
<div class="row"><div class="label">收款单位</div><div class="value">{{payee}}</div></div>
<div class="sign-row">
<div class="sign"><div class="sign-label">会计</div><div class="sign-line">签字</div></div>
<div class="stamp">财务<br>专用章</div>
<div class="sign"><div class="sign-label">出纳</div><div class="sign-line">签字</div></div>
</div>
</div></body></html>`,
	}
}

func quotationTemplate() *BuiltinTemplate {
	return &BuiltinTemplate{
		ID:          "quotation",
		Name:        "报价单",
		Category:    "sales",
		Description: "产品/服务报价单模板",
		Schema: map[string]interface{}{
			"quote_no":   "string",
			"date":       "string",
			"validity":   "string",
			"customer":   "string",
			"contact":    "string",
			"salesman":   "string",
			"items":      []interface{}{},
			"subtotal":   "number",
			"discount":   "number",
			"tax":        "number",
			"total":      "number",
		},
		HTML: `<!DOCTYPE html><html><head><meta charset="UTF-8"><title>报价单</title>
<style>
body{font-family:"Microsoft YaHei",sans-serif;padding:30px;color:#333}
.header{display:flex;justify-content:space-between;align-items:center;border-bottom:2px solid #2e7d32;padding-bottom:15px;margin-bottom:20px}
.logo{font-size:24px;font-weight:bold;color:#2e7d32}
.quote-info{text-align:right;color:#666;font-size:13px;line-height:1.8}
.customer-info{background:#f1f8e9;padding:15px;border-radius:4px;margin:15px 0}
.customer-info p{margin:5px 0}
table{width:100%;border-collapse:collapse;margin:20px 0;font-size:13px}
th{background:#2e7d32;color:#fff;padding:10px;text-align:center;font-weight:normal}
td{border:1px solid #e8f5e9;padding:8px 10px}
.right{text-align:right}
.center{text-align:center}
.total-row{background:#e8f5e9;font-weight:bold}
.grand-total{text-align:right;padding:15px;background:#fffde7;margin-top:15px;border-radius:4px}
.grand-total .num{font-size:24px;color:#c62828;font-weight:bold}
.footer{display:flex;justify-content:space-between;margin-top:40px}
.terms{flex:1;font-size:12px;color:#666}
.terms h4{color:#2e7d32;margin:0 0 10px}
.sign{width:200px;text-align:center}
.sign-line{border-top:1px solid #333;margin-top:40px;padding-top:5px}
</style></head><body>
<div class="header">
<div class="logo">📊 报价单 QUOTATION</div>
<div class="quote-info">
报价单号：{{quote_no}}<br>
报价日期：{{date}}<br>
有效期至：{{validity}}
</div></div>
<div class="customer-info">
<p><strong>客户名称：</strong>{{customer}} &nbsp;&nbsp; <strong>联系人：</strong>{{contact}}</p>
<p><strong>业务员：</strong>{{salesman}}</p>
</div>
<table>
<thead><tr>
<th style="width:6%">序号</th><th>产品/服务名称</th><th>规格型号</th>
<th style="width:8%">单位</th><th style="width:8%">数量</th>
<th style="width:12%">单价</th><th style="width:6%">折扣</th>
<th style="width:12%">小计</th></tr></thead>
<tbody>
<tr><td class="center">1</td><td>产品 A</td><td>Standard</td><td class="center">件</td>
<td class="center">10</td><td class="right">1,000.00</td><td class="center">5%</td><td class="right">9,500.00</td></tr>
<tr><td class="center">2</td><td>产品 B</td><td>Pro</td><td class="center">件</td>
<td class="center">5</td><td class="right">2,000.00</td><td class="center">-</td><td class="right">10,000.00</td></tr>
<tr><td class="center">3</td><td>实施服务</td><td>标准</td><td class="center">人天</td>
<td class="center">20</td><td class="right">800.00</td><td class="center">-</td><td class="right">16,000.00</td></tr>
</tbody>
<tfoot>
<tr class="total-row"><td colspan="7" class="right">小计</td><td class="right">{{subtotal}}</td></tr>
<tr class="total-row"><td colspan="7" class="right">折扣</td><td class="right">-{{discount}}</td></tr>
<tr class="total-row"><td colspan="7" class="right">税额</td><td class="right">{{tax}}</td></tr>
</tfoot></table>
<div class="grand-total">
<strong>价税合计：</strong><span class="num">¥ {{total}}</span>
</div>
<div class="footer">
<div class="terms">
<h4>📌 备注说明</h4>
1. 以上报价含增值税专用发票<br>
2. 付款方式：预付 30%，验收后付清余款<br>
3. 交货期：合同签订后 15 个工作日
</div>
<div class="sign">
<div>业务员签字</div>
<div class="sign-line">{{salesman}}</div>
</div></div>
</body></html>`,
	}
}

func deliveryOrderTemplate() *BuiltinTemplate {
	return &BuiltinTemplate{
		ID:          "delivery_order",
		Name:        "送货单",
		Category:    "logistics",
		Description: "仓库发货送货单模板",
		Schema: map[string]interface{}{
			"order_no":   "string",
			"date":       "string",
			"customer":   "string",
			"address":    "string",
			"contact":    "string",
			"phone":      "string",
			"warehouse":  "string",
			"deliverer":  "string",
			"items":      []interface{}{},
			"total_qty":  "number",
			"remark":     "string",
		},
		HTML: `<!DOCTYPE html><html><head><meta charset="UTF-8"><title>送货单</title>
<style>
body{font-family:SimSun,serif;padding:20px}
.order{border:1px solid #333;padding:15px}
.title{text-align:center;font-size:28px;font-weight:bold;margin-bottom:15px;letter-spacing:15px;border-bottom:2px solid #333;padding-bottom:10px}
.info{display:grid;grid-template-columns:repeat(3,1fr);gap:10px;font-size:14px;padding:10px 0;border-bottom:1px dashed #999}
.info .label{font-weight:bold;color:#333}
table{width:100%;border-collapse:collapse;margin:10px 0;font-size:13px}
th,td{border:1px solid #999;padding:6px 8px;text-align:center}
th{background:#f0f0f0}
.remark{padding:8px;border:1px solid #999;margin:10px 0;min-height:40px;font-size:13px}
.sign-area{display:grid;grid-template-columns:repeat(4,1fr);gap:10px;margin-top:20px;font-size:13px}
.sign-box{text-align:center}
.sign-line{border-top:1px solid #333;margin-top:30px;padding-top:3px}
</style></head><body>
<div class="order">
<div class="title">送 货 单</div>
<div class="info">
<div><span class="label">单号：</span>{{order_no}}</div>
<div><span class="label">日期：</span>{{date}}</div>
<div><span class="label">仓库：</span>{{warehouse}}</div>
<div><span class="label">客户：</span>{{customer}}</div>
<div><span class="label">地址：</span>{{address}}</div>
<div><span class="label">联系人：</span>{{contact}} / {{phone}}</div>
</div>
<table>
<thead><tr>
<th style="width:6%">序号</th><th style="width:35%">商品名称</th>
<th style="width:12%">规格</th><th style="width:8%">单位</th>
<th style="width:10%">数量</th><th style="width:10%">单价</th>
<th style="width:12%">金额</th><th>备注</th>
</tr></thead>
<tbody>
<tr><td>1</td><td>商品名称 A</td><td>标准装</td><td>箱</td><td>10</td><td>100</td><td>1,000</td><td></td></tr>
<tr><td>2</td><td>商品名称 B</td><td>大包装</td><td>件</td><td>5</td><td>200</td><td>1,000</td><td></td></tr>
<tr><td>3</td><td>商品名称 C</td><td>-</td><td>个</td><td>20</td><td>50</td><td>1,000</td><td></td></tr>
<tr><td colspan="4"><strong>合计</strong></td><td><strong>{{total_qty}}</strong></td>
<td></td><td><strong>3,000</strong></td><td></td></tr>
</tbody></table>
<div class="remark"><strong>备注：</strong>{{remark}}</div>
<div class="sign-area">
<div class="sign-box">制单人<div class="sign-line"></div></div>
<div class="sign-box">送货人<div class="sign-line">{{deliverer}}</div></div>
<div class="sign-box">收货人<div class="sign-line"></div></div>
<div class="sign-box">客户签收<div class="sign-line"></div></div>
</div>
</div></body></html>`,
	}
}
