package mq

import (
	"context"
	"encoding/json"
	"log"
	"time"

	"gorm.io/gorm"
)

// LocalMessage 对应 local_messages 表：业务事务内写入，RabbitMQ 发布失败时由重试协程兜底。
type LocalMessage struct {
	ID          int64      `gorm:"primaryKey;column:id" json:"id"`
	EventID     string     `gorm:"column:event_id" json:"event_id"`
	EventType   string     `gorm:"column:event_type" json:"event_type"`
	Payload     string     `gorm:"column:payload" json:"payload"`
	Status      int8       `gorm:"column:status" json:"status"` // 0待发送 1已发送 2失败
	RetryCount  int        `gorm:"column:retry_count" json:"retry_count"`
	NextRetryAt *time.Time `gorm:"column:next_retry_at" json:"next_retry_at"`
	CreatedAt   time.Time  `gorm:"column:created_at" json:"created_at"`
	SentAt      *time.Time `gorm:"column:sent_at" json:"sent_at"`
}

func (LocalMessage) TableName() string {
	return "local_messages"
}

// NewLocalMessage 根据事件生成待写入的本地消息记录。
func NewLocalMessage(ev Event) (*LocalMessage, error) {
	if ev.EventID == "" {
		ev.EventID = NewEventID()
	}
	if ev.CreatedAt == 0 {
		ev.CreatedAt = time.Now().UnixMilli()
	}
	payload, err := json.Marshal(ev)
	if err != nil {
		return nil, err
	}
	next := time.Now().Add(10 * time.Second)
	return &LocalMessage{
		EventID:     ev.EventID,
		EventType:   ev.EventType,
		Payload:     string(payload),
		Status:      0,
		RetryCount:  0,
		NextRetryAt: &next,
		CreatedAt:   time.Now(),
	}, nil
}

// Event 把本地消息还原成事件对象。
func (m *LocalMessage) Event() (Event, error) {
	var ev Event
	err := json.Unmarshal([]byte(m.Payload), &ev)
	return ev, err
}

// InsertLocalMessage 在业务事务 tx 中插入一条待发送事件记录；与业务写入同事务提交/回滚。
func InsertLocalMessage(tx *gorm.DB, ev Event) (*LocalMessage, error) {
	msg, err := NewLocalMessage(ev)
	if err != nil {
		return nil, err
	}
	if err := tx.Create(msg).Error; err != nil {
		return nil, err
	}
	return msg, nil
}

func retryBackoff(retryCount int) time.Duration {
	n := 1 << uint(min(retryCount, 5)) // 1,2,4,8,16,32 秒
	return time.Duration(n) * time.Second
}

// PublishLocalMessage 直接发布一条本地消息，并根据发布结果更新 local_messages 状态。
func PublishLocalMessage(ctx context.Context, db *gorm.DB, msg *LocalMessage) error {
	ev, err := msg.Event()
	if err != nil {
		return err
	}
	if err := PublishEvent(ctx, ev); err != nil {
		next := time.Now().Add(retryBackoff(msg.RetryCount))
		if uerr := db.WithContext(ctx).Table("local_messages").
			Where("id = ?", msg.ID).
			Updates(map[string]interface{}{
				"status":        2,
				"retry_count":   gorm.Expr("retry_count + 1"),
				"next_retry_at": next,
			}).Error; uerr != nil {
			log.Printf("更新本地消息失败状态出错 id=%d: %v", msg.ID, uerr)
		}
		return err
	}
	now := time.Now()
	if uerr := db.WithContext(ctx).Table("local_messages").
		Where("id = ?", msg.ID).
		Updates(map[string]interface{}{
			"status":  1,
			"sent_at": now,
		}).Error; uerr != nil {
		log.Printf("更新本地消息已发送状态出错 id=%d: %v", msg.ID, uerr)
	}
	return nil
}

// StartRetryLoop 在业务服务进程内启动轻量重试协程：只处理指定前缀/类型的事件，重发发布失败的本地消息。
func StartRetryLoop(ctx context.Context, db *gorm.DB, eventTypes []string) {
	go func() {
		ticker := time.NewTicker(3 * time.Second)
		defer ticker.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
				retryPendingLocalMessages(ctx, db, eventTypes)
			}
		}
	}()
}

func retryPendingLocalMessages(ctx context.Context, db *gorm.DB, eventTypes []string) {
	if len(eventTypes) == 0 {
		return
	}
	var msgs []LocalMessage
	now := time.Now()
	err := db.WithContext(ctx).Table("local_messages").
		Where("status IN ? AND (next_retry_at IS NULL OR next_retry_at <= ?) AND event_type IN ?",
			[]int{0, 2}, now, eventTypes).
		Order("id ASC").
		Limit(20).
		Find(&msgs).Error
	if err != nil {
		log.Printf("查询待重试本地消息失败: %v", err)
		return
	}
	for i := range msgs {
		msg := &msgs[i]
		if err := PublishLocalMessage(ctx, db, msg); err != nil {
			log.Printf("重试发布本地消息失败 id=%d event_id=%s: %v", msg.ID, msg.EventID, err)
		}
	}
}
