package handler

import (
	"context"
	"fmt"
	"log"
	"time"

	"demotest/base-service/global"
	"demotest/common/mq"
	util "demotest/common/redisutil"
)

const consumedEventTTL = 7 * 24 * time.Hour

// HandleCountEvent 消费点赞/评论/关注事件并更新 Redis 计数。
// 以 MySQL 关系表为事实源重新计算绝对计数，再写入 Redis，因此重复消费也是幂等的。
func HandleCountEvent(ctx context.Context, ev mq.Event) error {
	if ev.EventID == "" {
		return fmt.Errorf("事件缺少 event_id")
	}
	dedupeKey := "mq:consumed:" + ev.EventID
	ok, err := global.RS.SetNX(dedupeKey, "1", consumedEventTTL).Result()
	if err != nil {
		return fmt.Errorf("写入消费幂等标记失败: %w", err)
	}
	if !ok {
		return nil // 重复事件，直接 ACK
	}
	if err := processCountEvent(ctx, ev); err != nil {
		// 处理失败删除幂等标记，允许重试；计数的绝对赋值保证部分重试不会重复累加
		_ = global.RS.Del(dedupeKey).Err()
		return err
	}
	return nil
}

func processCountEvent(ctx context.Context, ev mq.Event) error {
	db := global.DB.WithContext(ctx)
	switch ev.EventType {
	case mq.EventFavoriteLike, mq.EventFavoriteUnlike:
		if ev.VideoID <= 0 || ev.UserID <= 0 || ev.AuthorID <= 0 {
			return fmt.Errorf("点赞事件参数不完整: %+v", ev)
		}
		var videoFavoriteCount, userFavoriteCount, authorTotalFavorited int64
		if err := db.Table("favorites").Where("video_id = ?", ev.VideoID).Count(&videoFavoriteCount).Error; err != nil {
			return fmt.Errorf("统计视频点赞数失败: %w", err)
		}
		if err := db.Table("favorites").Where("user_id = ?", ev.UserID).Count(&userFavoriteCount).Error; err != nil {
			return fmt.Errorf("统计用户喜欢数失败: %w", err)
		}
		if err := db.Table("favorites").
			Joins("JOIN videos ON favorites.video_id = videos.video_id").
			Where("videos.user_id = ?", ev.AuthorID).
			Count(&authorTotalFavorited).Error; err != nil {
			return fmt.Errorf("统计作者获赞数失败: %w", err)
		}
		if err := util.SetVideoFavoriteCount(ev.VideoID, videoFavoriteCount); err != nil {
			return fmt.Errorf("更新视频点赞缓存失败: %w", err)
		}
		if err := util.SetUserCounts(ev.UserID, map[string]int64{"favoriteCount": userFavoriteCount}); err != nil {
			return fmt.Errorf("更新用户喜欢数缓存失败: %w", err)
		}
		if err := util.SetUserCounts(ev.AuthorID, map[string]int64{"totalFavorited": authorTotalFavorited}); err != nil {
			return fmt.Errorf("更新作者获赞数缓存失败: %w", err)
		}

	case mq.EventCommentAdd, mq.EventCommentDelete:
		if ev.VideoID <= 0 {
			return fmt.Errorf("评论事件缺少 video_id: %+v", ev)
		}
		var commentCount int64
		if err := db.Table("comments").
			Where("video_id = ? AND deleted_at IS NULL", ev.VideoID).
			Count(&commentCount).Error; err != nil {
			return fmt.Errorf("统计视频评论数失败: %w", err)
		}
		if err := util.SetVideoCommentCount(ev.VideoID, commentCount); err != nil {
			return fmt.Errorf("更新视频评论数缓存失败: %w", err)
		}

	case mq.EventFollowAdd, mq.EventFollowRemove:
		if ev.UserID <= 0 || ev.ToUserID <= 0 {
			return fmt.Errorf("关注事件参数不完整: %+v", ev)
		}
		var followCount, followerCount int64
		if err := db.Table("attention").Where("user_id = ?", ev.UserID).Count(&followCount).Error; err != nil {
			return fmt.Errorf("统计关注数失败: %w", err)
		}
		if err := db.Table("attention").Where("to_user_id = ?", ev.ToUserID).Count(&followerCount).Error; err != nil {
			return fmt.Errorf("统计粉丝数失败: %w", err)
		}
		if err := util.SetUserCounts(ev.UserID, map[string]int64{"followCount": followCount}); err != nil {
			return fmt.Errorf("更新关注数缓存失败: %w", err)
		}
		if err := util.SetUserCounts(ev.ToUserID, map[string]int64{"followerCount": followerCount}); err != nil {
			return fmt.Errorf("更新粉丝数缓存失败: %w", err)
		}

	default:
		log.Printf("未知的计数事件类型，忽略: %s event_id=%s", ev.EventType, ev.EventID)
	}
	return nil
}
