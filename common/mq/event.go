// Package mq 封装 RabbitMQ 的拓扑声明、事件发布、消费与本地消息表兜底重试。
package mq

import (
	"crypto/rand"
	"encoding/hex"
	"time"
)

// 事件类型（同时作为 RabbitMQ routing key）
const (
	EventFavoriteLike   = "favorite.like"
	EventFavoriteUnlike = "favorite.unlike"
	EventCommentAdd     = "comment.add"
	EventCommentDelete  = "comment.delete"
	EventFollowAdd      = "follow.add"
	EventFollowRemove   = "follow.remove"
	EventVideoProcess   = "video.process" // 视频封面异步生成
)

// Event 是发送到 RabbitMQ 的事件。字段按事件类型按需填充。
type Event struct {
	EventID     string `json:"event_id"`
	EventType   string `json:"event_type"`
	UserID      int64  `json:"user_id,omitempty"`      // 点赞/评论/关注操作者
	VideoID     int64  `json:"video_id,omitempty"`     // 点赞/评论/视频处理的视频 ID
	AuthorID    int64  `json:"author_id,omitempty"`    // 视频作者 ID（点赞事件用）
	ToUserID    int64  `json:"to_user_id,omitempty"`   // 被关注者 ID（关注事件用）
	VideoKey    string `json:"video_key,omitempty"`    // 本地视频文件名（video.process）
	CoverKey    string `json:"cover_key,omitempty"`    // 本地封面文件名（video.process）
	StorageMode string `json:"storage_mode,omitempty"` // 存储模式（video.process）
	CreatedAt   int64  `json:"created_at"`             // 毫秒时间戳
}

// NewEventID 生成 32 位十六进制事件 ID。
func NewEventID() string {
	b := make([]byte, 16)
	if _, err := rand.Read(b); err != nil {
		return hex.EncodeToString([]byte(time.Now().Format("20060102150405.000000000")))
	}
	return hex.EncodeToString(b)
}
