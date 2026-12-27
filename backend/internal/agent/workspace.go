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
	skill("alert-batch", "prepare_alert_batch"),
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

const maxBatchAlerts = 20

var targetID = object{"type": "string", "description": "当前页面或工具返回的对象 id，不能使用规则编号", "pattern": identifier.String()}
var reasonField = object{"type": "string", "description": "仅备注、关闭和误报需要，使用用户提供的原话", "minLength": 1, "maxLength": 2000}
var registry = []Tool{
	tool("workspace_summary", "metrics.read", "汇总全部时段的待处置告警、数据集和任务", map[string]object{}),
	tool("list_alerts", "alerts.read", "按触发时间倒序查告警，返回总数、规则、严重性、状态和归属。默认 active 含未认领和已认领，待认领用 open，本人负责用 owner=me。默认 5 条", map[string]object{
		"owner": choices([]string{"me"}), "rule_id": object{"type": "string", "description": "规则编号，例如 R-001", "pattern": identifier.String()},
		"status":   choices([]string{"active", "open", "acknowledged", "closed", "false_positive", "all"}),
		"limit":    object{"type": "integer", "minimum": 1, "maximum": maxBatchAlerts},
		"severity": choices([]string{"low", "medium", "high", "critical"}), "offset": pageOffset,
	}),
	tool("get_alert", "alerts.read", "读取单条告警的命中和当前处置状态", map[string]object{"id": targetID}, "id"),
	tool("alert_history", "alerts.read", "按版本倒序查看单条告警的处置动作和状态变化，不返回备注原文，每页 5 条", map[string]object{"id": targetID, "offset": pageOffset}, "id"),
	tool("list_tasks", "tasks.read", "按创建时间倒序查分析任务，每页 5 条", map[string]object{
		"status": choices([]string{"queued", "running", "committing", "succeeded", "failed"}), "offset": pageOffset,
	}),
	tool("get_task", "tasks.read", "核对单条任务的执行结果和进度", map[string]object{"id": targetID}, "id"),
	tool("task_alerts", "alerts.read", "查询该任务新增和复用的所有关联告警，包含终态，每页 5 条", map[string]object{"id": targetID, "offset": pageOffset}, "id"),
	tool("list_sources", "sources.read", "按需关注程度查日志源的健康和错误码，每页 5 条", map[string]object{
		"health": choices([]string{"pending", "disabled", "failed", "backlogged", "uncollected", "healthy"}), "offset": pageOffset,
	}),
	tool("get_source", "sources.read", "查询指定日志源的健康状态和最近 5 次采集、测试结果", map[string]object{"id": targetID}, "id"),
	tool("prepare_source_test", "sources.test", "准备测试已授权日志源的连接，只生成待确认操作", map[string]object{"id": targetID}, "id"),
	tool("prepare_source_retry", "sources.retry", "准备重试采集，可能触发告警和通知，只生成待确认操作", map[string]object{"id": targetID}, "id"),
	tool("prepare_rerun", "tasks.rerun", "准备按原快照重跑，只生成待确认操作", map[string]object{"id": targetID}, "id"),
	tool("prepare_alert", "alerts.act", "准备认领、备注、关闭、误报或证据调查。只生成待确认操作，comment、close 和 false_positive 要求理由", map[string]object{
		"id": targetID, "action": choices([]string{"claim", "comment", "close", "false_positive", "explain", "related"}),
		"reason": reasonField,
	}, "id", "action"),
	tool("prepare_alert_batch", "alerts.act", "一次核对明确选定的多条告警，按当前权限、状态和版本生成一份待确认预览，不写入。仅认领无需理由", map[string]object{
		"ids":    object{"type": "array", "items": targetID, "minItems": 1, "maxItems": maxBatchAlerts, "uniqueItems": true},
		"action": choices([]string{"claim", "comment", "close", "false_positive"}), "reason": reasonField,
	}, "ids", "action"),
}
var pageOffset = object{"type": "integer", "minimum": 0, "maximum": 1000, "description": "首页为 0。仅在 has_more 为真且需要更多记录时按实际页长递增"}

// 同时约束模型引用类型和读取该对象所需的权限。
var toolTarget = map[string]string{
	"get_alert": "alert", "alert_history": "alert", "prepare_alert": "alert", "prepare_alert_batch": "alert",
	"get_task": "task", "task_alerts": "task", "prepare_rerun": "task",
	"get_source": "source", "prepare_source_test": "source", "prepare_source_retry": "source",
}

func (w Workspace) Tools() []Tool {
	var out []Tool
	for _, t := range registry {
		if !slices.Contains(w.permissions, t.permission) {
			continue
		}
		kind := toolTarget[t.Name]
		if kind != "" && !slices.Contains(w.permissions, kind+"s.read") {
			continue
		}
		if t.Name == "prepare_alert_batch" && !slices.Contains(w.permissions, "alerts.claim") {
			continue
		}
		if (kind == "source" || t.Name == "list_sources") && w.sources == nil {
			continue
		}
		if kind == "source" && t.permission != "sources.read" && w.user.Role != auth.Admin {
			continue
		}
		out = append(out, t)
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
	ID       string   `json:"id"`
	IDs      []string `json:"ids"`
	Limit    int      `json:"limit"`
	Owner    string   `json:"owner"`
	RuleID   string   `json:"rule_id"`
	Status   string   `json:"status"`
	Severity string   `json:"severity"`
	Health   string   `json:"health"`
	Offset   int      `json:"offset"`
	Action   string   `json:"action"`
	Reason   string   `json:"reason"`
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
	if fields["id"] != nil && !identifier.MatchString(p.ID) || fields["rule_id"] != nil && !identifier.MatchString(p.RuleID) || p.Offset < 0 || p.Offset > 1000 {
		return p, ErrParameters
	}
	if fields["ids"] != nil {
		if len(p.IDs) == 0 || len(p.IDs) > maxBatchAlerts {
			return p, ErrParameters
		}
		for i, id := range p.IDs {
			if !identifier.MatchString(id) || slices.Contains(p.IDs[:i], id) {
				return p, ErrParameters
			}
		}
	}
	if fields["limit"] != nil && (p.Limit < 1 || p.Limit > maxBatchAlerts) {
		return p, ErrParameters
	}
	// 规范化默认值，让省略参数与显式默认值共享本轮查询。
	if p.Limit == 0 {
		p.Limit = 5
	}
	if name == "list_alerts" && p.Status == "" {
		p.Status = "active"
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
	Summary  string      `json:"summary"`
	Items    []Item      `json:"items,omitempty"`
	More     bool        `json:"has_more"`
	Proposal *Proposal   `json:"proposal,omitempty"`
	Batch    *AlertBatch `json:"batch,omitempty"`
}

var labels = map[string]string{
	"count": "次数规则", "distinct": "去重计数规则", "sequence": "事件序列规则",
	"low": "低危", "medium": "中危", "high": "高危", "critical": "严重",
	"open": "待处置", "acknowledged": "已认领", "closed": "已关闭", "false_positive": "误报",
	"queued": "排队中", "running": "运行中", "committing": "正在发布", "succeeded": "已完成", "failed": "失败",
	"pending": "待授权", "disabled": "已停用", "backlogged": "积压", "uncollected": "未采集", "healthy": "正常",
	"claim": "认领", "assign": "转派", "comment": "备注", "close": "关闭",
	"scheduled": "定时采集", "test": "连接测试", "retry": "重试采集",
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
	f := analysis.Filter{Limit: p.Limit, Offset: p.Offset, Status: p.Status, Severity: p.Severity}
	switch name {
	case "workspace_summary":
		m, err := a.Summary(ctx, nil, nil)
		if err != nil {
			return out, ErrQuery
		}
		out.Summary = fmt.Sprintf("全部 %d 条告警中，%d 条待处置。共 %d 个数据集，%d 行解析异常。分析任务成功 %d 个，失败 %d 个。", m.Alerts, m.Active, m.Datasets, m.ErrorLines, m.Succeeded, m.Failed)
	case "list_alerts", "task_alerts":
		f.RuleID = p.RuleID
		if p.Owner == "me" {
			f.AssigneeID = w.user.ID
		}
		if name == "task_alerts" {
			task, err := a.Task(ctx, p.ID)
			if err != nil {
				return out, lookupError(err)
			}
			if task.Deleted {
				return out, analysis.ErrNotFound
			}
			f.TaskID = task.ID
			p.Status = "all"
		}
		if p.Status == "all" {
			f.Status = ""
		}
		page, err := a.AlertSummaries(ctx, f)
		if err != nil {
			return out, ErrQuery
		}
		out.Summary = fmt.Sprintf("符合条件的告警共 %d 条，本页 %d 条。", page.Total, len(page.Items))
		out.More = page.HasMore
		for _, v := range page.Items {
			out.Items = append(out.Items, w.alertItem(v))
		}
	case "prepare_alert_batch":
		alerts, err := a.AlertSummariesByID(ctx, p.IDs)
		if err != nil {
			return out, lookupError(err)
		}
		if len(alerts) != len(p.IDs) {
			return out, analysis.ErrNotFound
		}
		return w.batchPreview(alerts, p.Action, p.Reason), nil
	case "alert_history":
		page, err := a.AlertActions(ctx, p.ID, f.Limit, f.Offset)
		if err != nil {
			return out, lookupError(err)
		}
		out.More = page.HasMore
		out.Summary = fmt.Sprintf("本页有 %d 条处置记录，按版本倒序排列。", len(page.Items))
		for _, v := range page.Items {
			out.Summary += fmt.Sprintf("\nv%d · %s · %s → %s · %s UTC", v.RowVersion, labels[v.Action], labels[v.FromStatus], labels[v.ToStatus], time.UnixMicro(v.CreatedAt).UTC().Format("2006-01-02 15:04"))
		}
		out.Items = []Item{{Target{"alert", p.ID}, "查看完整处置记录"}}
	case "get_alert", "prepare_alert":
		v, err := a.Alert(ctx, p.ID)
		if err != nil {
			return out, lookupError(err)
		}
		item := Item{Target{"alert", v.ID}, fmt.Sprintf("%s v%d · %s · %s · %s", v.Finding.RuleID, v.Finding.RuleVersion, labels[v.Finding.Severity], labels[v.Status], w.ownership(v.AssigneeID))}
		out.Items = []Item{item}
		out.Summary = fmt.Sprintf("%s命中，阈值为 %d，共有 %d 条证据。", labels[v.Finding.DetectionType], v.Finding.Threshold, len(v.Finding.Evidence))
		if name == "prepare_alert" {
			if err := w.checkAction(v.Status, v.AssigneeID, p.Action); err != nil {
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
			out.Items = append(out.Items, sourceItem(src))
		}
	case "get_source", "prepare_source_test", "prepare_source_retry":
		return w.sourceObservation(ctx, name, p.ID)
	default:
		return out, ErrTool
	}
	return out, nil
}

func lookupError(err error) error {
	if errors.Is(err, analysis.ErrNotFound) || errors.Is(err, collection.ErrNotFound) {
		return analysis.ErrNotFound
	}
	return ErrQuery
}

func sourceItem(src collection.Source) Item {
	label := labels[src.Health]
	if src.LastError != nil {
		label += " · " + src.LastError.Code
	}
	return Item{Target{"source", src.ID}, label}
}

func (w Workspace) sourceObservation(ctx context.Context, name, id string) (Observation, error) {
	src, err := w.sources.Get(ctx, id)
	if err != nil {
		return Observation{}, lookupError(err)
	}
	if src.Health == "deleted" {
		return Observation{}, analysis.ErrNotFound
	}
	item := sourceItem(src)
	out := Observation{Items: []Item{item}}
	page, err := w.sources.Attempts(ctx, id, 5, 0, collection.AttemptFilter{})
	if err != nil {
		return Observation{}, lookupError(err)
	}
	if name != "get_source" {
		if src.Health == "pending" {
			return Observation{}, collection.ErrPending
		}
		if slices.ContainsFunc(page.Items, func(attempt collection.Attempt) bool {
			return attempt.Status == "queued" || attempt.Status == "running"
		}) {
			return Observation{}, collection.ErrBusy
		}
		action := strings.TrimPrefix(name, "prepare_source_")
		out.Summary = "确认后将测试已配置的日志源连接，不推进采集断点。"
		if action == "retry" {
			if !src.Enabled {
				return Observation{}, collection.ErrDisabled
			}
			out.Summary = "确认后将排队读取新增日志，可能触发分析、告警和通知。"
		}
		out.Proposal = &Proposal{Target: item.Target, Action: action, Version: src.Version}
		return out, nil
	}
	out.More = page.HasMore
	out.Summary = fmt.Sprintf("当前状态为%s，采集间隔 %d 秒。最近有 %d 条执行记录。", labels[src.Health], src.Interval, len(page.Items))
	for _, attempt := range page.Items {
		out.Summary += fmt.Sprintf("\n%s UTC · %s · %s", time.UnixMicro(attempt.CreatedAt).UTC().Format("2006-01-02 15:04"), labels[attempt.Kind], labels[attempt.Status])
		if attempt.Error != nil {
			out.Summary += " · " + attempt.Error.Code
		} else if attempt.Status == "succeeded" && attempt.Kind != "test" {
			out.Summary += fmt.Sprintf(" · 有效 %d 行，异常 %d 行", attempt.Valid, attempt.Invalid)
		}
	}
	return out, nil
}

func (w Workspace) checkAction(status, assignee, action string) error {
	switch action {
	case "explain", "related":
		if w.service.model == nil {
			return ErrDisabled
		}
	case "claim":
		if !slices.Contains(w.permissions, "alerts.claim") {
			return ErrDenied
		}
		if status != "open" || assignee != "" {
			return analysis.ErrAlertState
		}
	default:
		if w.user.Role != auth.Admin && assignee != w.user.ID {
			return ErrDenied
		}
		if action != "comment" && (status != "acknowledged" || assignee == "") {
			return analysis.ErrAlertState
		}
	}
	return nil
}
