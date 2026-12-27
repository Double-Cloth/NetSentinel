package agent

import (
	"context"
	"errors"
	"maps"
	"slices"
	"strings"
)

// 缓存只在一条用户消息内有效。键来自已校验、补齐默认值并解析引用的参数。
// 缓存值只包含可返回模型的临时引用，绝不缓存可执行预览。
type chatTurn struct {
	Reply
	refs            references
	ids             map[string]bool
	cache           map[function]string
	summaries       []string
	limited, finish bool
}

func (t *chatTurn) partial() Reply {
	t.Answer = "本轮已停止查询，未生成操作预览。请缩小范围或使用本地技能。"
	if len(t.summaries) > 0 {
		t.Answer = "以下为本轮已核对的部分结果，未生成操作预览。\n" + strings.Join(t.summaries, "\n")
	}
	return t.Reply
}

func (t *chatTurn) observe(ctx context.Context, w Workspace, calls []call, question string, authorized func() bool) ([]message, error) {
	// 同组只能使用模型发出请求前已见的引用，不能猜测同组另一查询将生成的编号。
	known := maps.Clone(t.refs)
	prepare := false
	for _, c := range calls {
		if t.ids[c.ID] {
			return nil, errProtocol
		}
		t.ids[c.ID] = true
		prepare = prepare || strings.HasPrefix(c.Function.Name, "prepare_")
	}
	if prepare && len(calls) > 1 {
		// 兼容模型把批量认领拆成多次单项认领。混合读写、重复目标和其他组合一律拒绝。
		var ids []string
		for _, c := range calls {
			p, err := w.parse(c.Function.Name, []byte(c.Function.Arguments))
			if err != nil || c.Function.Name != "prepare_alert" || p.Action != "claim" || slices.Contains(ids, p.ID) {
				return nil, modelFailure("请一次只请求一种操作，先查询并核对目标")
			}
			ids = append(ids, p.ID)
		}
		batch := function{"prepare_alert_batch", encoded(object{"ids": ids, "action": "claim"})}
		p, err := w.resolve(known, batch)
		if err != nil {
			return nil, err
		}
		result, err := w.run(ctx, batch.Name, p)
		if err != nil {
			return nil, err
		}
		t.preview(batch.Name, result)
		return nil, nil
	}

	var results []message
	before := len(t.cache)
	for i, c := range calls {
		if i > 0 && !authorized() {
			return nil, ErrDenied
		}
		content, err := t.call(ctx, w, known, c.Function, question)
		if err != nil || t.Answer != "" {
			return nil, err
		}
		results = append(results, message{Role: "tool", CallID: c.ID, Content: content})
	}
	// 给无效参数一次修正机会；只有重复调用时提前收尾。
	t.finish = len(t.cache) >= maxChatQueries || before == len(t.cache) && len(t.ids) > len(calls)
	return results, nil
}

func (t *chatTurn) call(ctx context.Context, w Workspace, known references, fn function, question string) (string, error) {
	p, err := w.resolve(known, fn)
	if err != nil {
		return encoded(object{"error": err.Error()}), nil
	}
	if fn.Name == "prepare_alert_batch" && p.Reason != "" && !strings.Contains(question, p.Reason) {
		return encoded(object{"error": "请用户在本轮明确提供共同理由，不能代拟或沿用历史理由"}), nil
	}
	key := function{fn.Name, encoded(p)}
	if cached, ok := t.cache[key]; ok {
		return cached, nil
	}
	if len(t.cache) >= maxChatQueries {
		t.limited = true
		return encoded(object{"error": "已到本轮查询上限，请用已返回结果作答并说明缺口"}), nil
	}
	result, err := w.run(ctx, fn.Name, p)
	switch {
	case errors.Is(err, ErrQuery):
		return "", err
	case err != nil:
		t.cache[key] = encoded(object{"error": err.Error()})
	case strings.HasPrefix(fn.Name, "prepare_"):
		t.preview(fn.Name, result)
		return "", nil
	default:
		t.cache[key] = t.record(fn.Name, result)
	}
	return t.cache[key], nil
}

func (t *chatTurn) preview(name string, result Observation) {
	t.Steps = append(t.Steps, name)
	t.Answer, t.Items, t.Proposal, t.Batch = result.Summary, result.Items, result.Proposal, result.Batch
}

func (t *chatTurn) record(name string, result Observation) string {
	t.Steps = append(t.Steps, name)
	t.summaries = append(t.summaries, result.Summary)
	for j, item := range result.Items {
		if index := slices.IndexFunc(t.Items, func(i Item) bool { return i.Target == item.Target }); index >= 0 {
			t.Items[index] = item
		} else if len(t.Items) < maxChatItems {
			t.Items = append(t.Items, item)
		} else {
			t.limited = true
			result.Items = result.Items[:j]
			result.More = true
			result.Summary += " 本轮展示对象已满，仅可引用已返回的条目。"
			break
		}
		result.Items[j].ID = t.refs.alias(item.Target)
	}
	return encoded(result)
}
