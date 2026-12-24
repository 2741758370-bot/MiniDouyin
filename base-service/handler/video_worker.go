package handler

import (
	"context"
	"fmt"
	"log"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"demotest/base-service/global"
	"demotest/base-service/model"
	"demotest/common/config"
	"demotest/common/mq"
)

const videoEventDedupeTTL = 7 * 24 * time.Hour

// VideoProcessTask 是视频封面异步处理任务。
type VideoProcessTask struct {
	VideoID     int64
	VideoKey    string
	CoverKey    string
	StorageMode string
}

type videoTaskWithDone struct {
	task VideoProcessTask
	done chan error
}

// VideoWorkerPool 是固定数量 goroutine 的 worker pool：限制并发执行的 ffmpeg 数量。
type VideoWorkerPool struct {
	jobs    chan videoTaskWithDone
	workers int
	wg      sync.WaitGroup
}

// StartVideoWorkerPool 启动 workers 个固定消费任务的 goroutine。
func StartVideoWorkerPool(ctx context.Context, workers int) *VideoWorkerPool {
	if workers <= 0 {
		workers = 1
	}
	p := &VideoWorkerPool{
		jobs:    make(chan videoTaskWithDone, 100),
		workers: workers,
	}
	for i := 1; i <= workers; i++ {
		p.wg.Add(1)
		go func(workerID int) {
			defer p.wg.Done()
			for {
				select {
				case <-ctx.Done():
					return
				case jt := <-p.jobs:
					err := p.processTask(jt.task)
					jt.done <- err
				}
			}
		}(i)
	}
	log.Printf("视频封面处理 worker pool 已启动，workers=%d", workers)
	return p
}

// Process 提交任务到 worker pool 并等待执行结果（用于 MQ 消费完成后再 ACK）。
func (p *VideoWorkerPool) Process(ctx context.Context, task VideoProcessTask) error {
	done := make(chan error, 1)
	select {
	case p.jobs <- videoTaskWithDone{task: task, done: done}:
	case <-ctx.Done():
		return ctx.Err()
	}
	select {
	case err := <-done:
		return err
	case <-ctx.Done():
		return ctx.Err()
	}
}

func (p *VideoWorkerPool) processTask(task VideoProcessTask) error {
	mode := strings.ToLower(task.StorageMode)
	if mode == "" {
		mode = strings.ToLower(config.StorageMode)
	}
	if mode != "local" {
		return fmt.Errorf("异步封面处理仅支持 local 存储模式，收到: %s", mode)
	}
	if task.VideoID <= 0 || task.VideoKey == "" || task.CoverKey == "" {
		return fmt.Errorf("视频处理任务参数不完整: %+v", task)
	}

	videoPath := filepath.Join(config.UploadDir, "videos", task.VideoKey)
	coverDir := filepath.Join(config.UploadDir, "covers")
	if err := os.MkdirAll(coverDir, 0o755); err != nil {
		return fmt.Errorf("创建封面目录失败: %w", err)
	}
	coverPath := filepath.Join(coverDir, task.CoverKey)

	if err := extractVideoFrame(videoPath, coverPath); err != nil {
		log.Printf("视频封面生成失败，标记 status=2 videoID=%d file=%s: %v", task.VideoID, videoPath, err)
		_ = os.Remove(coverPath)
		if uerr := global.DB.Table("videos").Where("video_id = ?", task.VideoID).
			Update("status", 2).Error; uerr != nil {
			return fmt.Errorf("更新视频失败状态出错: %w", uerr)
		}
		// 源文件损坏/ffmpeg 失败属于永久失败，ACK 掉消息，避免死循环重试
		return nil
	}

	coverURL := strings.TrimRight(config.MediaBaseURL, "/") + "/covers/" + task.CoverKey
	if err := global.DB.Table("videos").Where("video_id = ?", task.VideoID).
		Updates(map[string]interface{}{
			"cover_url": coverURL,
			"status":    1,
		}).Error; err != nil {
		return fmt.Errorf("更新视频封面失败: %w", err)
	}
	log.Printf("视频封面生成成功 videoID=%d coverURL=%s", task.VideoID, coverURL)
	return nil
}

// HandleVideoProcessEvent 是 video.process 事件的 MQ 消费者处理函数。
func HandleVideoProcessEvent(pool *VideoWorkerPool) mq.Handler {
	return func(ctx context.Context, ev mq.Event) error {
		if ev.VideoID <= 0 || ev.VideoKey == "" || ev.CoverKey == "" {
			return fmt.Errorf("video.process 事件参数不完整: %+v", ev)
		}
		// 消费幂等：同一事件重复投递只执行一次
		if ev.EventID != "" {
			key := "mq:consumed:" + ev.EventID
			ok, err := global.RS.SetNX(key, "1", videoEventDedupeTTL).Result()
			if err != nil {
				return fmt.Errorf("写入视频事件幂等标记失败: %w", err)
			}
			if !ok {
				return nil
			}
			task := VideoProcessTask{
				VideoID:     ev.VideoID,
				VideoKey:    ev.VideoKey,
				CoverKey:    ev.CoverKey,
				StorageMode: ev.StorageMode,
			}
			if err := pool.Process(ctx, task); err != nil {
				_ = global.RS.Del(key).Err()
				return err
			}
			return nil
		}
		return pool.Process(ctx, VideoProcessTask{
			VideoID:     ev.VideoID,
			VideoKey:    ev.VideoKey,
			CoverKey:    ev.CoverKey,
			StorageMode: ev.StorageMode,
		})
	}
}

// BackfillMissingCovers 为历史已存在但 cover_url 为空、本地存储的视频补发封面处理事件。
// 每个视频只尝试一次：先把 status 从 1 改成 0，worker 处理完成后置为 1（成功）或 2（失败）。
func BackfillMissingCovers(ctx context.Context) {
	var videos []model.Video
	if err := global.DB.WithContext(ctx).Table("videos").
		Where("status = ? AND cover_url = '' AND play_url LIKE ?", 1, "%/media/videos/%").
		Find(&videos).Error; err != nil {
		log.Printf("查询待补封面视频失败: %v", err)
		return
	}
	for _, v := range videos {
		if ctx.Err() != nil {
			return
		}
		u, err := url.Parse(v.PlayURL)
		if err != nil {
			continue
		}
		videoKey := filepath.Base(u.Path)
		if videoKey == "" || videoKey == "." || videoKey == "/" {
			continue
		}
		coverKey := strings.TrimSuffix(videoKey, filepath.Ext(videoKey)) + ".jpg"

		res := global.DB.WithContext(ctx).Table("videos").
			Where("video_id = ? AND status = 1 AND cover_url = ''", v.VideoID).
			Update("status", 0)
		if res.Error != nil {
			log.Printf("标记待补封面视频 status=0 失败 videoID=%d: %v", v.VideoID, res.Error)
			continue
		}
		if res.RowsAffected == 0 {
			continue
		}

		ev := mq.Event{
			EventID:     mq.NewEventID(),
			EventType:   mq.EventVideoProcess,
			VideoID:     v.VideoID,
			VideoKey:    videoKey,
			CoverKey:    coverKey,
			StorageMode: "local",
			CreatedAt:   time.Now().UnixMilli(),
		}
		msg, err := mq.NewLocalMessage(ev)
		if err != nil {
			log.Printf("创建补封面本地消息失败 videoID=%d: %v", v.VideoID, err)
			_ = global.DB.Table("videos").Where("video_id = ?", v.VideoID).Update("status", 1).Error
			continue
		}
		if err := global.DB.WithContext(ctx).Create(msg).Error; err != nil {
			log.Printf("保存补封面本地消息失败 videoID=%d: %v", v.VideoID, err)
			_ = global.DB.Table("videos").Where("video_id = ?", v.VideoID).Update("status", 1).Error
			continue
		}
		if err := mq.PublishLocalMessage(ctx, global.DB, msg); err != nil {
			log.Printf("补封面事件发送 MQ 失败，稍后重试 videoID=%d: %v", v.VideoID, err)
		} else {
			log.Printf("已投递历史视频补封面任务 videoID=%d videoKey=%s", v.VideoID, videoKey)
		}
	}
}
