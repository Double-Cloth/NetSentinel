package agent

import (
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/json"
	"errors"
	"regexp"
	"strings"
	"time"

	"github.com/Double-Cloth/NetSentinel/backend/internal/pagination"
	"github.com/Double-Cloth/NetSentinel/backend/internal/repository"
)

var (
	conversationID  = regexp.MustCompile("^[a-f0-9]{8}-[a-f0-9]{4}-4[a-f0-9]{3}-[89ab][a-f0-9]{3}-[a-f0-9]{12}$")
	ErrConversation = errors.New("对话已更新或已删除，请从历史对话重新打开")
	ErrArchive      = errors.New("无法保存对话，请稍后重试")
)

type ConversationRef struct {
	ID      string `json:"id"`
	Version int64  `json:"row_version"`
}

type ConversationInfo struct {
	ConversationRef
	Title   string `json:"title"`
	Updated int64  `json:"updated_at_us"`
}

type Conversation struct {
	ConversationInfo
	Entries []Exchange `json:"entries"`
}

// 存档只含用于阅读和继续追问的内容，不含可提交的操作、版本或幂等键。
type Exchange struct {
	Question string   `json:"question"`
	Answer   string   `json:"answer"`
	Steps    []string `json:"steps"`
	Items    []Item   `json:"items"`
	Created  int64    `json:"created_at_us"`
}

type SavedReply struct {
	Reply
	Conversation ConversationInfo `json:"conversation"`
}

const ownConversations = ` FROM agent_conversations c
 JOIN users u ON u.id=c.actor_id AND u.role=c.role AND u.enabled=1
 WHERE c.actor_id=? AND c.role=?`

func (w Workspace) Conversations(ctx context.Context, limit, offset int) (pagination.Page[ConversationInfo], error) {
	page := pagination.New[ConversationInfo](limit, offset)
	if !pagination.Valid(limit, offset) {
		return page, ErrMessage
	}
	rows, err := w.service.db.QueryContext(ctx, `SELECT c.id,c.row_version,c.title,c.updated_at`+ownConversations+
		` ORDER BY c.updated_at DESC,c.id LIMIT ? OFFSET ?`, w.user.ID, w.user.Role, limit+1, offset)
	if err != nil {
		return page, err
	}
	defer rows.Close()
	for page.Next(rows) {
		var c ConversationInfo
		if err := rows.Scan(&c.ID, &c.Version, &c.Title, &c.Updated); err != nil {
			return page, err
		}
		page.Items = append(page.Items, c)
	}
	return page, rows.Err()
}

func (w Workspace) Conversation(ctx context.Context, id string) (Conversation, error) {
	var c Conversation
	var raw string
	err := w.service.db.QueryRowContext(ctx, `SELECT c.id,c.row_version,c.title,c.updated_at,c.entries_json`+ownConversations+
		` AND c.id=?`, w.user.ID, w.user.Role, id).Scan(&c.ID, &c.Version, &c.Title, &c.Updated, &raw)
	if err != nil {
		return c, err
	}
	err = json.Unmarshal([]byte(raw), &c.Entries)
	return c, err
}

func (c Conversation) history() []Turn {
	var history []Turn
	for _, entry := range c.Entries[max(0, len(c.Entries)-4):] {
		answer := []rune(entry.Answer)
		turn := Turn{Question: entry.Question, Answer: string(answer[:min(2000, len(answer))])}
		for _, item := range entry.Items {
			turn.Targets = append(turn.Targets, item.Target)
		}
		history = append(history, turn)
	}
	return history
}

// 记录清除边界，避免等待模型时发生全量清除，旧回答随后又写回新库。
const lastPurge = `SELECT coalesce((SELECT id FROM audit_logs WHERE object_type='dataset' AND object_id='all'
 AND action='dataset.purge' ORDER BY created_at DESC,id DESC LIMIT 1),'')`

func (w Workspace) SavedChat(ctx context.Context, in ChatInput, ref ConversationRef, request string, authorized func() bool) (SavedReply, error) {
	if !conversationID.MatchString(ref.ID) || ref.Version < 0 || in.History != nil {
		return SavedReply{}, ErrMessage
	}
	var purge string
	if err := w.service.db.QueryRowContext(ctx, lastPurge).Scan(&purge); err != nil {
		return SavedReply{}, ErrQuery
	}
	c := Conversation{ConversationInfo: ConversationInfo{ConversationRef: ref}}
	if ref.Version > 0 {
		var err error
		c, err = w.Conversation(ctx, ref.ID)
		if errors.Is(err, sql.ErrNoRows) || err == nil && c.Version != ref.Version {
			return SavedReply{}, ErrConversation
		}
		if err != nil {
			return SavedReply{}, ErrQuery
		}
		in.History = c.history()
	}
	reply, err := w.Chat(ctx, in, authorized)
	if err != nil {
		return SavedReply{}, err
	}
	if !authorized() {
		return SavedReply{}, ErrDenied
	}
	question := strings.TrimSpace(in.Message)
	for _, s := range w.Skills() {
		if s.Name == in.Skill {
			question = s.Title
		}
	}
	if ref.Version == 0 {
		title := []rune(strings.Join(strings.Fields(question), " "))
		c.Title = string(title[:min(48, len(title))])
	}
	c.Updated = time.Now().UnixMicro()
	entry := Exchange{question, reply.Answer, reply.Steps, reply.Items, c.Updated}
	if reply.Proposal != nil || reply.Batch != nil {
		entry.Answer += "\n本轮曾生成操作预览，提交结果请以业务详情为准。"
	}
	c.Entries = append(c.Entries[max(0, len(c.Entries)-29):], entry)
	c.Version++
	if err := w.saveConversation(ctx, c, purge, request); err != nil {
		if errors.Is(err, ErrConversation) || errors.Is(err, ErrDenied) {
			return SavedReply{}, err
		}
		return SavedReply{}, ErrArchive
	}
	return SavedReply{reply, c.ConversationInfo}, nil
}

func (w Workspace) saveConversation(ctx context.Context, c Conversation, purge, request string) error {
	raw, err := json.Marshal(c.Entries)
	if err != nil {
		return err
	}
	tx, err := w.service.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	var latest string
	if err := tx.QueryRowContext(ctx, lastPurge).Scan(&latest); err != nil {
		return err
	}
	if latest != purge {
		return ErrConversation
	}
	if c.Version == 1 {
		err = repository.ExecOne(ctx, tx, ErrConversation, `INSERT INTO agent_conversations(id,actor_id,role,title,entries_json,row_version,updated_at)
 VALUES(?,?,?,?,?,1,?) ON CONFLICT(id) DO NOTHING`, c.ID, w.user.ID, w.user.Role, c.Title, string(raw), c.Updated)
	} else {
		err = repository.ExecOne(ctx, tx, ErrConversation, `UPDATE agent_conversations SET entries_json=?,row_version=row_version+1,updated_at=?
 WHERE id=? AND actor_id=? AND role=? AND row_version=?`, string(raw), c.Updated, c.ID, w.user.ID, w.user.Role, c.Version-1)
	}
	if err != nil {
		return err
	}
	return w.commitConversation(ctx, tx, c.ID, request, "append")
}

func (w Workspace) DeleteConversation(ctx context.Context, ref ConversationRef, request string) error {
	if !conversationID.MatchString(ref.ID) || ref.Version < 1 {
		return ErrMessage
	}
	tx, err := w.service.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if err := repository.ExecOne(ctx, tx, ErrConversation, `DELETE FROM agent_conversations
 WHERE id=? AND actor_id=? AND role=? AND row_version=?`, ref.ID, w.user.ID, w.user.Role, ref.Version); err != nil {
		return err
	}
	return w.commitConversation(ctx, tx, ref.ID, request, "delete")
}

func (w Workspace) commitConversation(ctx context.Context, tx *sql.Tx, id, request, action string) error {
	// 同一事务内复核账号，并且只审计操作元数据。
	if err := repository.ExecOne(ctx, tx, ErrDenied, `INSERT INTO audit_logs(id,actor_id,action,object_type,object_id,request_id,change_json,result,created_at)
 SELECT ?,id,?,'conversation',?,?,'{}','success',? FROM users WHERE id=? AND role=? AND enabled=1`,
		rand.Text(), "conversation."+action, id, request, time.Now().UnixMicro(), w.user.ID, w.user.Role); err != nil {
		return err
	}
	return tx.Commit()
}
