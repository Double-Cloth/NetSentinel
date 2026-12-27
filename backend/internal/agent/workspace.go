package agent

import (
	"context"
	"embed"
	"encoding/json/jsontext"
	json "encoding/json/v2"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/Double-Cloth/NetSentinel/backend/internal/analysis"
	"github.com/Double-Cloth/NetSentinel/backend/internal/auth"
	"github.com/Double-Cloth/NetSentinel/backend/internal/collection"
)

//go:embed skills/*/SKILL.md
var skillFiles embed.FS

type Skill struct {
	Name        string `json:"name"`
	Title       string `json:"title"`
	Description string `json:"description"`
	Text        string `json:"-"`
	tool        string
}

func skill(name, tool string) Skill {
	data, err := skillFiles.ReadFile("skills/" + name + "/SKILL.md")
	if err != nil {
		panic(err)
	}
	text := strings.ReplaceAll(string(data), "\r\n", "\n")
	// 仅识别仓库内固定的单行元数据，不读取上传文件或执行脚本。
	_, rest, ok := strings.Cut(text, "---\nname: "+name+"\ndescription: ")
	description, body, _ := strings.Cut(rest, "\n---\n\n# ")
	title, _, _ := strings.Cut(body, "\n")
	if !ok || title == "" || description == "" {
		panic("内置技能格式错误：" + name)
	}
	return Skill{name, title, description, text, tool}
}

var skills = []Skill{
	skill("shift-briefing", "workspace_summary"),
	skill("alert-triage", "list_alerts"),
	skill("task-review", "list_tasks"),
	skill("source-health", "list_sources"),
}

type Workspace struct {
	service     *Service
	sources     *collection.Service
	user        auth.User
	permissions []string
}

func (s *Service) Workspace(session auth.Session, sources *collection.Service) Workspace {
	return Workspace{s, sources, session.User, session.Permissions}
}

type Tool struct {
	Name        string      `json:"name"`
	Description string      `json:"description"`
	InputSchema inputSchema `json:"inputSchema"`
	permission  string
}

type inputSchema struct {
	Type       string            `json:"type"`
	Properties map[string]object `json:"properties"`
	Required   []string          `json:"required,omitempty"`
	Additional bool              `json:"additionalProperties"`
}

func tool(name, permission, description string, properties map[string]object, required ...string) Tool {
	return Tool{name, description, inputSchema{"object", properties, required, false}, permission}
}

var targetID = object{"type": "string", "description": "指定的对象编号，或工具返回的 id", "pattern": identifier.String()}
var registry = []Tool{
	tool("workspace_summary", "metrics.read", "汇总全部时段的待处置告警、数据集和任务", map[string]object{}),
	tool("list_alerts", "alerts.read", "按触发时间倒序查告警，默认待处置，每页 5 条", map[string]object{
		"status":   choices([]string{"active", "open", "acknowledged", "closed", "false_positive", "all"}),
		"severity": choices([]string{"low", "medium", "high", "critical"}), "offset": pageOffset,
	}),
	tool("get_alert", "alerts.read", "读取单条告警的命中和当前处置状态", map[string]object{"id": targetID}, "id"),
	tool("list_tasks", "tasks.read", "按创建时间倒序查分析任务，每页 5 条", map[string]object{
		"status": choices([]string{"queued", "running", "committing", "succeeded", "failed"}), "offset": pageOffset,
	}),
	tool("get_task", "tasks.read", "核对单条任务的执行结果和进度", map[string]object{"id": targetID}, "id"),
	tool("list_sources", "sources.read", "按需关注程度查日志源的健康和错误码，每页 5 条", map[string]object{
		"health": choices([]string{"pending", "disabled", "failed", "backlogged", "uncollected", "healthy"}), "offset": pageOffset,
	}),
	tool("prepare_rerun", "tasks.rerun", "准备按原快照重跑，只生成待确认操作", map[string]object{"id": targetID}, "id"),
	tool("prepare_alert", "alerts.act", "准备认领、备注、关闭、误报或证据调查。只生成待确认操作，comment、close 和 false_positive 要求理由", map[string]object{
		"id": targetID, "action": choices([]string{"claim", "comment", "close", "false_positive", "explain", "related"}),
		"reason": object{"type": "string", "minLength": 1, "maxLength": 2000},
	}, "id", "action"),
}
var pageOffset = object{"type": "integer", "minimum": 0, "maximum": 1000}

func (w Workspace) Tools() []Tool {
	var out []Tool
	for _, t := range registry {
		if slices.Contains(w.permissions, t.permission) && (t.Name != "list_sources" || w.sources != nil) {
			out = append(out, t)
		}
	}
	return out
}

func (w Workspace) Skills() []Skill {
	var out []Skill
	tools := w.Tools()
	for _, skill := range skills {
		if slices.ContainsFunc(tools, func(t Tool) bool { return t.Name == skill.tool }) {
			out = append(out, skill)
		}
	}
	return out
}

func (w Workspace) Capabilities() any {
	info := object{"skills": w.Skills(), "tools": w.Tools(), "model_available": w.service.model != nil, "unavailable": w.service.unavailable}
	if client, ok := w.service.model.(*chat); ok && client.deepseek {
		info["provider"] = "DeepSeek"
	}
	return info
}

var (
	ErrTool       = errors.New("工具不存在或当前账号无权使用")
	ErrParameters = errors.New("工具参数不符合约定，请核对目标、筛选条件和理由")
	ErrQuery      = errors.New("读取工作台数据失败，请重试")
)

type parameters struct {
	ID       string `json:"id"`
	Status   string `json:"status"`
	Severity string `json:"severity"`
	Health   string `json:"health"`
	Offset   int    `json:"offset"`
	Action   string `json:"action"`
	Reason   string `json:"reason"`
}

// MCP 与对话共用相同的参数边界。拒绝重复键、显式 null 和跨工具借用字段。
func (w Workspace) parse(name string, raw []byte) (parameters, error) {
	var p parameters
	tools := w.Tools()
	index := slices.IndexFunc(tools, func(t Tool) bool { return t.Name == name })
	if index < 0 {
		return p, ErrTool
	}
	schema := tools[index].InputSchema
	var fields map[string]jsontext.Value
	if json.Unmarshal(raw, &fields) != nil || fields == nil || json.Unmarshal(raw, &p, json.RejectUnknownMembers(true)) != nil {
		return p, ErrParameters
	}
	for _, key := range schema.Required {
		if fields[key] == nil {
			return p, ErrParameters
		}
	}
	for key, v := range fields {
		property, ok := schema.Properties[key]
		if !ok || v.Kind() == 'n' {
			return p, ErrParameters
		}
		if options, ok := property["enum"].([]string); ok {
			var value string
			if json.Unmarshal(v, &value) != nil || !slices.Contains(options, value) {
				return p, ErrParameters
			}
		}
	}
	if fields["id"] != nil && !identifier.MatchString(p.ID) || p.Offset < 0 || p.Offset > 1000 {
		return p, ErrParameters
	}
	p.Reason = strings.TrimSpace(p.Reason)
	needsReason := slices.Contains([]string{"comment", "close", "false_positive"}, p.Action)
	if needsReason != (fields["reason"] != nil) || needsReason && (p.Reason == "" || utf8.RuneCountInString(p.Reason) > 2000 || strings.ContainsRune(p.Reason, 0)) {
		return p, ErrParameters
	}
	return p, nil
}

type Target struct {
	Kind string `json:"kind"`
	ID   string `json:"id"`
}
type Item struct {
	Target
	Label string `json:"label"`
}
type Proposal struct {
	Target
	Action  string `json:"action"`
	Version int64  `json:"row_version,omitempty"`
	Reason  string `json:"reason,omitempty"`
}
type Observation struct {
	Summary  string    `json:"summary"`
	Items    []Item    `json:"items,omitempty"`
	More     bool      `json:"has_more"`
	Proposal *Proposal `json:"proposal,omitempty"`
}

var labels = map[string]string{
	"count": "次数规则", "distinct": "去重计数规则", "sequence": "事件序列规则",
	"low": "低危", "medium": "中危", "high": "高危", "critical": "严重",
	"open": "待处置", "acknowledged": "已认领", "closed": "已关闭", "false_positive": "误报",
	"queued": "排队中", "running": "运行中", "committing": "正在发布", "succeeded": "已完成", "failed": "失败",
	"pending": "待授权", "disabled": "已停用", "backlogged": "积压", "uncollected": "未采集", "healthy": "正常",
}

func taskItem(t analysis.Task) Item {
	label := fmt.Sprintf("%s · 事件 %d/%d · 新增 %d，复用 %d", labels[t.Status], t.ProcessedEvents, t.TotalEvents, t.NewAlerts, t.ReusedAlerts)
	if t.ErrorCode != "" {
		label += " · " + t.ErrorCode
	}
	return Item{Target{"task", t.ID}, label}
}

func (w Workspace) Call(ctx context.Context, name string, raw []byte) (Observation, error) {
	p, err := w.parse(name, raw)
	if err != nil {
		return Observation{}, err
	}
	return w.run(ctx, name, p)
}

// 只返回白名单数据。工具不持有任何写入能力，确认由原业务接口独立鉴权并提交。
func (w Workspace) run(parent context.Context, name string, p parameters) (Observation, error) {
	ctx, cancel := context.WithTimeout(parent, 4*time.Second)
	defer cancel()
	var out Observation
	a := w.service.analysis
	f := analysis.Filter{Limit: 5, Offset: p.Offset, Status: p.Status, Severity: p.Severity}
	switch name {
	case "workspace_summary":
		m, err := a.Summary(ctx, nil, nil)
		if err != nil {
			return out, ErrQuery
		}
		out.Summary = fmt.Sprintf("全部 %d 条告警中，%d 条待处置。共 %d 个数据集，%d 行解析异常。分析任务成功 %d 个，失败 %d 个。", m.Alerts, m.Active, m.Datasets, m.ErrorLines, m.Succeeded, m.Failed)
	case "list_alerts":
		switch p.Status {
		case "":
			f.Status = "active"
		case "all":
			f.Status = ""
		}
		page, err := a.AlertSummaries(ctx, f)
		if err != nil {
			return out, ErrQuery
		}
		out.Summary = fmt.Sprintf("符合条件的告警共 %d 条，本页 %d 条。", page.Total, len(page.Items))
		out.More = page.HasMore
		for _, v := range page.Items {
			out.Items = append(out.Items, Item{Target{"alert", v.ID}, fmt.Sprintf("%s v%d · %s · %s", v.Finding.RuleID, v.Finding.RuleVersion, labels[v.Finding.Severity], labels[v.Status])})
		}
	case "get_alert", "prepare_alert":
		v, err := a.Alert(ctx, p.ID)
		if err != nil {
			return out, lookupError(err)
		}
		owner := "未分配"
		if v.AssigneeID == w.user.ID {
			owner = "本人负责"
		} else if v.AssigneeID != "" {
			owner = "其他人负责"
		}
		item := Item{Target{"alert", v.ID}, fmt.Sprintf("%s v%d · %s · %s · %s", v.Finding.RuleID, v.Finding.RuleVersion, labels[v.Finding.Severity], labels[v.Status], owner)}
		out.Items = []Item{item}
		out.Summary = fmt.Sprintf("%s命中，阈值为 %d，共有 %d 条证据。", labels[v.Finding.DetectionType], v.Finding.Threshold, len(v.Finding.Evidence))
		if name == "prepare_alert" {
			if err := w.checkAction(v, p.Action); err != nil {
				return Observation{}, err
			}
			out.Proposal = &Proposal{item.Target, p.Action, v.RowVersion, p.Reason}
		}
	case "list_tasks":
		page, err := a.Tasks(ctx, f)
		if err != nil {
			return out, ErrQuery
		}
		out.More = page.HasMore
		out.Summary = fmt.Sprintf("本页有 %d 个分析任务，按创建时间倒序排列。", len(page.Items))
		for _, t := range page.Items {
			out.Items = append(out.Items, taskItem(t))
		}
	case "get_task", "prepare_rerun":
		t, err := a.Task(ctx, p.ID)
		if err != nil {
			return out, lookupError(err)
		}
		if t.Deleted {
			return out, analysis.ErrNotFound
		}
		out.Items = []Item{taskItem(t)}
		out.Summary = "已核对分析任务。"
		if name == "prepare_rerun" {
			if t.Status != "succeeded" && t.Status != "failed" || t.Snapshot.DatasetID == "" {
				return Observation{}, errors.New("仅可重跑有快照且已结束的任务")
			}
			out.Proposal = &Proposal{Target: Target{"task", t.ID}, Action: "rerun"}
			out.Summary = "将使用原快照创建新的分析任务。"
		}
	case "list_sources":
		page, err := w.sources.List(ctx, f.Limit, f.Offset, collection.SourceFilter{Attention: true, Health: p.Health})
		if err != nil {
			return out, ErrQuery
		}
		out.More = page.HasMore
		out.Summary = fmt.Sprintf("本页有 %d 个日志源，优先显示失败和积压的来源。", len(page.Items))
		for _, src := range page.Items {
			label := labels[src.Health]
			if src.LastError != nil {
				label += " · " + src.LastError.Code
			}
			out.Items = append(out.Items, Item{Target{"source", src.ID}, label})
		}
	default:
		return out, ErrTool
	}
	return out, nil
}

func lookupError(err error) error {
	if errors.Is(err, analysis.ErrNotFound) {
		return analysis.ErrNotFound
	}
	return ErrQuery
}

func (w Workspace) checkAction(v analysis.Alert, action string) error {
	switch action {
	case "explain", "related":
		if w.service.model == nil {
			return ErrDisabled
		}
	case "claim":
		if !slices.Contains(w.permissions, "alerts.claim") {
			return ErrDenied
		}
		if v.Status != "open" || v.AssigneeID != "" {
			return analysis.ErrAlertState
		}
	default:
		if w.user.Role != auth.Admin && v.AssigneeID != w.user.ID {
			return ErrDenied
		}
		if action != "comment" && (v.Status != "acknowledged" || v.AssigneeID == "") {
			return analysis.ErrAlertState
		}
	}
	return nil
}
