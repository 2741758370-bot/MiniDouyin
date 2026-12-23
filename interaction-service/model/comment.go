// Package model 定义 interaction-service 用到的数据库表结构体（GORM 映射用）。
package model

import "gorm.io/gorm"

// Comment 评论表（对应 MySQL 的 comments 表）。
//
// 字段与列映射（GORM 默认把字段名按 snake_case 转成列名，这里也写了 column:"..." 提示）：
//
//	CommentId  -> comment_id  评论主键
//	VideoId    -> video_id    被评论的视频 id
//	UserId     -> user_id     评论者用户 id
//	Content    -> content     评论内容
//	CreateDate -> create_date 评论时间（Unix 毫秒级时间戳，创建时手动写入 time.Now().UnixMilli()）
//	DeletedAt  -> deleted_at  软删除时间（gorm.DeletedAt 类型）：非 NULL 表示已删除，
//	                           GORM 之后的普通查询会自动带上 deleted_at IS NULL 条件
type Comment struct {
	CommentId  int64          `json:"comment_id" column:"comment_id" gorm:"primaryKey;autoIncrement;not null"`
	VideoId    int64          `json:"video_id" column:"video_id" gorm:"not null"`
	UserId     int64          `json:"user_id" column:"user_id" gorm:"not null"`
	Content    string         `json:"content" column:"content"`
	CreateDate int64          `json:"create_date" gorm:"column:create_date;not null"`
	DeletedAt  gorm.DeletedAt `json:"deleted_at" column:"deleted_at"`
}
