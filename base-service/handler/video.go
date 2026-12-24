package handler

import (
	"context"
	"demotest/base-service/global"
	"demotest/base-service/model"
	vpb "demotest/base-service/videoproto"
	"demotest/common/config"
	"demotest/common/errcode"
	"demotest/common/mq"
	util "demotest/common/redisutil"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/qiniu/go-sdk/v7/auth/qbox"
	"github.com/qiniu/go-sdk/v7/storage"
	"go.uber.org/zap"
	"gorm.io/gorm"
)

/*
VideoPublish(context.Context, *PublishReq) (*PublishResp, error)
VideoList(context.Context, *VideoListReq) (*VideoListResp, error)
VideoStream(context.Context, *VideoStreamReq) (*VideoStreamResp, error)
*/
type VideoServe struct {
	vpb.UnimplementedVideoServiceServer
}

/*
	1.用户发布视频列表
	类似于视频流接口
*/

func (s *VideoServe) VideoList(ctx context.Context, req *vpb.VideoListReq) (*vpb.VideoListResp, error) {
	// 服务层校验 token：必须能在 Redis 查到有效 uid，而不只是非空
	uidStr, err := global.RS.Get(req.Token).Result()
	if err != nil || uidStr == "" {
		return &vpb.VideoListResp{
			StatusCode: errcode.Unauthorized,
			StatusMsg:  "登录已过期，请重新登录",
		}, nil
	}
	loginUID, err := strconv.ParseInt(uidStr, 10, 64)
	if err != nil || loginUID <= 0 {
		return &vpb.VideoListResp{
			StatusCode: errcode.Unauthorized,
			StatusMsg:  "登录已过期，请重新登录",
		}, nil
	}

	// 根据 user_id 查询用户信息
	var user model.User
	if err := global.DB.Table("user").Where("id = ?", req.UserId).First(&user).Error; err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return &vpb.VideoListResp{
				StatusCode: errcode.NotFound,
				StatusMsg:  "用户不存在",
			}, nil
		}
		zap.S().Errorw("查询用户失败", "userId", req.UserId, "err", err)
		return &vpb.VideoListResp{
			StatusCode: errcode.InternalError,
			StatusMsg:  "查询用户失败，请稍后重试",
		}, nil
	}
	// 根据 user_id 查询该用户发布的所有视频信息
	var videos []model.Video
	if err := global.DB.Table("videos").
		Select("videos.*, MAX(CASE WHEN favorites.user_id IS NOT NULL THEN true ELSE false END) AS is_favorite").
		Joins("LEFT JOIN favorites ON videos.video_id = favorites.video_id AND favorites.user_id = ?", loginUID).
		Where("videos.user_id = ?", req.UserId).
		Group("videos.video_id").
		Find(&videos).Error; err != nil {
		zap.S().Errorw("查询用户发布视频失败", "userId", req.UserId, "err", err)
		return &vpb.VideoListResp{
			StatusCode: errcode.InternalError,
			StatusMsg:  "查询视频失败，请稍后重试",
		}, nil
	}
	// 将查询到的用户信息放入每个视频对象中
	for i := range videos {
		videos[i].Author = user
	}

	// 查询当前登录用户是否关注了该用户（列表里所有视频作者都是同一个 user，只需查一次）
	var isFollow bool
	var followCount int64
	if err := global.DB.Table("attention").
		Where("user_id = ? AND to_user_id = ?", loginUID, user.Id).
		Count(&followCount).Error; err != nil {
		zap.S().Errorw("查询关注关系失败", "loginUID", loginUID, "targetId", user.Id, "err", err)
	} else {
		isFollow = followCount > 0
	}

	// 作者计数以 Redis 实时值为准（与 VideoStream 保持一致）；WorkCount 不在 Redis，仍用 DB
	totalFavorited, userFavoriteCount, followerCount, followCount, err := util.GetUserAllUserData(user.Id)
	if err != nil {
		zap.S().Warnw("读取作者计数失败", "userId", user.Id, "err", err)
	}

	// 批量读取该用户所有视频的点赞/评论计数（一次 Pipeline，替代循环逐条读 Redis）
	videoIDs := make([]int64, 0, len(videos))
	for _, video := range videos {
		videoIDs = append(videoIDs, video.VideoID)
	}
	videoCounts := util.GetVideosFavoriteAndCommentCount(videoIDs)

	var videoList []*vpb.Video

	for _, video := range videos {
		counts := videoCounts[video.VideoID]
		favoriteCount, commentCount := counts.FavoriteCount, counts.CommentCount
		videoProto := &vpb.Video{
			Author: &vpb.User{
				Id:              video.Author.Id,
				Name:            video.Author.Name,
				FollowCount:     followCount,
				FollowerCount:   followerCount,
				IsFollow:        isFollow,
				Avatar:          video.Author.Avatar,
				BackgroundImage: video.Author.BackgroundImage,
				Signature:       video.Author.Signature,
				TotalFavorited:  totalFavorited,
				WorkCount:       video.Author.WorkCount,
				FavoriteCount:   userFavoriteCount,
			},
			Id:            video.VideoID,
			PlayUrl:       video.PlayURL,
			CoverUrl:      video.CoverURL,
			FavoriteCount: favoriteCount,
			CommentCount:  commentCount,
			IsFavorite:    video.IsFavorite,
			Title:         video.Title,
		}

		videoList = append(videoList, videoProto)
	}
	resp := vpb.VideoListResp{
		StatusCode: errcode.Success,
		StatusMsg:  "success",
		VideoList:  videoList,
	}
	return &resp, nil
}

/*
2. 用户投稿接口（视频上传）
由 douyin-api 通过 gRPC 调用：api 层负责接收 HTTP multipart 并把文件字节放进 req.Data，
这里负责 token 鉴权、存储（local/qiniu）、ffmpeg 截封面、写 MySQL（videos + user.work_count）和初始化 Redis 计数。
*/
// detectVideoExt 根据文件头魔数粗略判断视频扩展名（PublishReq 只传 bytes，不带原文件名）。
func detectVideoExt(data []byte) string {
	if len(data) >= 12 && string(data[4:8]) == "ftyp" {
		return ".mp4"
	}
	if len(data) >= 4 && data[0] == 0x1A && data[1] == 0x45 && data[2] == 0xDF && data[3] == 0xA3 {
		return ".webm"
	}
	if len(data) >= 4 && string(data[0:4]) == "RIFF" {
		return ".avi"
	}
	if len(data) >= 3 && data[0] == 0x46 && data[1] == 0x4C && data[2] == 0x56 {
		return ".flv"
	}
	return ".mp4"
}

func extractVideoFrame(videoPath, imagePath string) error {
	ffmpegBin := strings.TrimSpace(config.FFmpegPath)
	if ffmpegBin == "" {
		ffmpegBin = "ffmpeg"
	}
	cmd := exec.Command(ffmpegBin, "-y", "-i", videoPath, "-ss", "00:00:00.001", "-vframes", "1", imagePath)
	if output, err := cmd.CombinedOutput(); err != nil {
		return fmt.Errorf("ffmpeg 截帧失败: %w: %s", err, string(output))
	}
	return nil
}

func qiniuUploadFile(ctx context.Context, localFile, key string) (string, error) {
	accessKey := config.QiniuAccessKey
	secretKey := config.QiniuSecretKey
	bucket := config.QiniuBucket
	domain := strings.TrimRight(config.QiniuDomain, "/")
	useHTTPS := config.QiniuUseHTTPS
	if accessKey == "" || secretKey == "" || bucket == "" || domain == "" {
		return "", errors.New("七牛云存储未配置（请设置 QINIU_ACCESS_KEY/QINIU_SECRET_KEY/QINIU_BUCKET/QINIU_DOMAIN）")
	}

	zone := storage.ZoneHuabei
	switch strings.ToLower(config.QiniuZone) {
	case "huadong":
		zone = storage.ZoneHuadong
	case "huanan":
		zone = storage.ZoneHuanan
	case "beimei":
		zone = storage.ZoneBeimei
	case "xinjiapo", "singapore":
		zone = storage.ZoneXinjiapo
	}

	cfg := storage.Config{Zone: &zone, UseHTTPS: useHTTPS, UseCdnDomains: true}
	putPolicy := storage.PutPolicy{Scope: bucket}
	mac := qbox.NewMac(accessKey, secretKey)
	upToken := putPolicy.UploadToken(mac)
	formUploader := storage.NewFormUploader(&cfg)
	ret := storage.PutRet{}
	putExtra := storage.PutExtra{}
	if err := formUploader.PutFile(ctx, &ret, upToken, key, localFile, &putExtra); err != nil {
		return "", fmt.Errorf("七牛上传失败: %w", err)
	}
	if !strings.HasPrefix(domain, "http://") && !strings.HasPrefix(domain, "https://") {
		scheme := "http://"
		if useHTTPS {
			scheme = "https://"
		}
		domain = scheme + domain
	}
	return domain + "/" + ret.Key, nil
}

func (s *VideoServe) VideoPublish(ctx context.Context, req *vpb.PublishReq) (*vpb.PublishResp, error) {
	fail := func(code, msg string) (*vpb.PublishResp, error) {
		return &vpb.PublishResp{StatusCode: code, StatusMessage: msg}, nil
	}

	// 1. token 鉴权
	uidStr := global.RS.Get(req.Token).Val()
	uid, err := strconv.ParseInt(uidStr, 10, 64)
	if uidStr == "" || err != nil || uid <= 0 {
		return fail("401", "请先登录")
	}

	// 2. 参数校验
	title := strings.TrimSpace(req.Title)
	if len(req.Data) == 0 {
		return fail("400", "视频文件为空")
	}
	const maxUploadSize = 200 << 20
	if int64(len(req.Data)) > maxUploadSize {
		return fail("400", "视频文件过大")
	}

	mode := strings.ToLower(config.StorageMode)
	uploadDir := config.UploadDir
	mediaBase := strings.TrimRight(config.MediaBaseURL, "/")
	ext := detectVideoExt(req.Data)
	videoKey := fmt.Sprintf("%d%s", time.Now().UnixNano(), ext)
	coverKey := fmt.Sprintf("%d.jpg", time.Now().UnixNano())

	var localVideoPath, playURL, coverURL string
	var savedLocalVideo string
	cleanupTemp := make([]string, 0, 2)
	defer func() {
		for _, p := range cleanupTemp {
			_ = os.Remove(p)
		}
	}()

	// 3. 保存/上传视频
	if mode == "qiniu" {
		// 七牛模式保持同步上传视频 + 封面的原有流程
		tmpFile, err := os.CreateTemp("", "douyin-upload-*"+ext)
		if err != nil {
			zap.S().Errorw("创建视频临时文件失败", "err", err)
			return fail("500", "保存上传文件失败")
		}
		localVideoPath = tmpFile.Name()
		cleanupTemp = append(cleanupTemp, localVideoPath)
		if _, err := tmpFile.Write(req.Data); err != nil {
			tmpFile.Close()
			return fail("500", "保存上传文件失败")
		}
		if err := tmpFile.Close(); err != nil {
			return fail("500", "保存上传文件失败")
		}
		playURL, err = qiniuUploadFile(ctx, localVideoPath, videoKey)
		if err != nil {
			zap.S().Errorw("上传视频到七牛失败", "err", err)
			return fail("500", "视频上传失败")
		}
		coverLocal := filepath.Join(os.TempDir(), coverKey)
		cleanupTemp = append(cleanupTemp, coverLocal)
		if err := extractVideoFrame(localVideoPath, coverLocal); err != nil {
			zap.S().Errorw("截取视频封面失败", "err", err)
			return fail("500", "视频封面截取失败")
		}
		coverURL, err = qiniuUploadFile(ctx, coverLocal, coverKey)
		if err != nil {
			zap.S().Errorw("上传封面到七牛失败", "err", err)
			return fail("500", "封面上传失败")
		}
	} else {
		// 本地模式：同步保存视频文件，封面截取交给 MQ + worker pool 异步处理
		videoDir := filepath.Join(uploadDir, "videos")
		if err := os.MkdirAll(videoDir, 0o755); err != nil {
			zap.S().Errorw("创建上传目录失败", "err", err)
			return fail("500", "保存上传文件失败")
		}
		localVideoPath = filepath.Join(videoDir, videoKey)
		if err := os.WriteFile(localVideoPath, req.Data, 0o644); err != nil {
			zap.S().Errorw("保存视频文件失败", "err", err)
			return fail("500", "保存上传文件失败")
		}
		savedLocalVideo = localVideoPath
		playURL = mediaBase + "/videos/" + videoKey
	}

	// 4. 写 MySQL：videos + user.work_count；本地模式同事务写 video.process 本地消息
	status := int8(1)
	if mode != "qiniu" {
		status = 0 // 0=封面处理中
	}
	row := model.Video{
		UserID:      uid,
		PlayURL:     playURL,
		CoverURL:    coverURL,
		Title:       title,
		CreatedTime: time.Now().UnixMilli(),
		Status:      status,
	}
	var localMsg *mq.LocalMessage
	txErr := global.DB.WithContext(ctx).Transaction(func(tx *gorm.DB) error {
		if err := tx.Table("videos").Create(&row).Error; err != nil {
			return err
		}
		r := tx.Table("user").Model(&model.User{}).Where("id = ?", uid).
			UpdateColumn("work_count", gorm.Expr("work_count + ?", 1))
		if r.Error != nil {
			return r.Error
		}
		if r.RowsAffected == 0 {
			zap.S().Errorw("更新用户作品数影响行数为 0", "uid", uid)
		}
		if mode != "qiniu" {
			ev := mq.Event{
				EventID:     mq.NewEventID(),
				EventType:   mq.EventVideoProcess,
				VideoID:     row.VideoID,
				VideoKey:    videoKey,
				CoverKey:    coverKey,
				StorageMode: "local",
				CreatedAt:   time.Now().UnixMilli(),
			}
			msg, err := mq.InsertLocalMessage(tx, ev)
			if err != nil {
				return err
			}
			localMsg = msg
		}
		return nil
	})
	if txErr != nil {
		zap.S().Errorw("保存视频记录失败", "err", txErr)
		if savedLocalVideo != "" {
			_ = os.Remove(savedLocalVideo)
		}
		return fail("500", "保存视频记录失败")
	}

	// 5. 本地模式：事务提交后直接发 MQ 触发异步封面处理；失败由 local_messages + 重试协程兜底
	if localMsg != nil {
		if pubErr := mq.PublishLocalMessage(ctx, global.DB, localMsg); pubErr != nil {
			zap.S().Errorw("视频封面处理任务发送 MQ 失败，稍后由重试协程补发",
				"videoID", row.VideoID, "err", pubErr)
		}
	}

	// 6. 初始化该视频的 Redis 计数缓存
	videoRedisKey := "video:" + strconv.FormatInt(row.VideoID, 10)
	if err := global.RS.HMSet(videoRedisKey, map[string]interface{}{
		"favorite":  "0",
		"comment":   "0",
		"liked":     "false",
		"commented": "false",
	}).Err(); err != nil {
		zap.S().Warnw("初始化新视频 Redis 计数失败", "videoID", row.VideoID, "err", err)
	}

	return &vpb.PublishResp{
		StatusCode:    "0",
		StatusMessage: "success",
	}, nil
}

/*
	3.视频流接口
*/

// defaultPageSize 是视频流每页条数（proto 的 VideoStreamReq 没有分页大小参数，先用常量）。
const defaultPageSize = 5

func (s *VideoServe) VideoStream(ctx context.Context, req *vpb.VideoStreamReq) (*vpb.VideoStreamResp, error) {
	// 首页视频流允许不登录（token 为空时 Intuid=0）；如果传了 token 就必须是有效的
	var Intuid int64
	if req.Token != "" {
		uidStr, err := global.RS.Get(req.Token).Result()
		if err != nil || uidStr == "" {
			return &vpb.VideoStreamResp{
				StatusCode: errcode.Unauthorized,
				StatusMsg:  "登录已过期，请重新登录",
			}, nil
		}
		Intuid, err = strconv.ParseInt(uidStr, 10, 64)
		if err != nil || Intuid <= 0 {
			return &vpb.VideoStreamResp{
				StatusCode: errcode.Unauthorized,
				StatusMsg:  "登录已过期，请重新登录",
			}, nil
		}
	}
	if req.LatestTime < 0 {
		return &vpb.VideoStreamResp{
			StatusCode: errcode.BadRequest,
			StatusMsg:  "latest_time 参数错误",
		}, nil
	}

	pageSize := defaultPageSize
	var videos []model.Video
	zap.S().Info("准备调用视频流服务")

	query := global.DB.WithContext(ctx).Table("videos").Order("created_time DESC, video_id DESC").Limit(pageSize)
	if req.LatestTime != 0 {
		query = query.Where("created_time < ?", req.LatestTime)
	}
	if err := query.Find(&videos).Error; err != nil {
		zap.S().Errorw("查询视频流失败", "latestTime", req.LatestTime, "err", err)
		return &vpb.VideoStreamResp{
			StatusCode: errcode.InternalError,
			StatusMsg:  "查询视频流失败，请稍后重试",
		}, nil
	}

	// 如果本页查满，可能还有与最后一条同时间戳的视频被 LIMIT 截断；把它们一起补进本页，
	// 避免下一页用 created_time < boundaryTime 时漏掉同一毫秒时间戳发布的视频。
	if len(videos) == pageSize {
		boundaryTime := videos[len(videos)-1].CreatedTime
		ids := make([]int64, 0, len(videos))
		for _, v := range videos {
			ids = append(ids, v.VideoID)
		}
		var moreSameTime []model.Video
		if err := global.DB.WithContext(ctx).Table("videos").
			Where("created_time = ? AND video_id NOT IN ?", boundaryTime, ids).
			Order("created_time DESC, video_id DESC").
			Find(&moreSameTime).Error; err != nil {
			zap.S().Warnw("补充同时间戳视频失败", "boundaryTime", boundaryTime, "err", err)
		} else {
			videos = append(videos, moreSameTime...)
		}
	}

	var nextTime int64
	if len(videos) > 0 {
		// 倒序查询，本页最后一条是本页最早发布的视频，作为下次请求的 latest_time
		nextTime = videos[len(videos)-1].CreatedTime
	}

	// 收集本页视频不重复的作者 id，一次 IN 查询批量取作者（替代每条视频查一次）
	authorIDSet := make(map[int64]struct{}, len(videos))
	for _, v := range videos {
		authorIDSet[v.UserID] = struct{}{}
	}
	authorIDs := make([]int64, 0, len(authorIDSet))
	for id := range authorIDSet {
		authorIDs = append(authorIDs, id)
	}
	authorMap := make(map[int64]model.User, len(authorIDs))
	if len(authorIDs) > 0 {
		var users []model.User
		if err := global.DB.WithContext(ctx).Table("user").Where("id IN ?", authorIDs).Find(&users).Error; err != nil {
			zap.S().Errorw("批量查询视频作者失败", "err", err)
			return &vpb.VideoStreamResp{
				StatusCode: errcode.InternalError,
				StatusMsg:  "查询视频流失败，请稍后重试",
			}, nil
		}
		for _, u := range users {
			authorMap[u.Id] = u
		}
	}
	for i := range videos {
		author, ok := authorMap[videos[i].UserID]
		if !ok {
			zap.S().Warnw("视频作者不存在", "videoID", videos[i].VideoID, "authorID", videos[i].UserID)
		}
		videos[i].Author = author
	}

	// 批量查询当前登录用户关注了本页哪些作者（一次 DB 查询替代每条视频查一次）
	followed := make(map[int64]bool)
	if Intuid > 0 && len(authorIDs) > 0 {
		var followedIDs []int64
		if err := global.DB.WithContext(ctx).Table("attention").
			Where("user_id = ? AND to_user_id IN ?", Intuid, authorIDs).
			Pluck("to_user_id", &followedIDs).Error; err != nil {
			zap.S().Errorw("批量查询关注关系失败", "err", err)
			return &vpb.VideoStreamResp{
				StatusCode: errcode.InternalError,
				StatusMsg:  "查询视频流失败，请稍后重试",
			}, nil
		}
		for _, id := range followedIDs {
			followed[id] = true
		}
	}

	// 作者计数、视频计数分别用一次 Pipeline 批量读取（替代循环内逐条读 Redis）
	authorCounts := util.GetUsersAllUserData(authorIDs)
	videoIDs := make([]int64, 0, len(videos))
	for _, v := range videos {
		videoIDs = append(videoIDs, v.VideoID)
	}
	videoCounts := util.GetVideosFavoriteAndCommentCount(videoIDs)

	// 批量查询当前登录用户是否点赞了本页视频（favorites 表：user_id + video_id）
	favoriteSet := make(map[int64]bool)
	if Intuid > 0 && len(videos) > 0 {
		var favVideoIDs []int64
		if err := global.DB.WithContext(ctx).Table("favorites").
			Where("user_id = ? AND video_id IN ?", Intuid, videoIDs).
			Pluck("video_id", &favVideoIDs).Error; err != nil {
			zap.S().Warnw("批量查询点赞状态失败", "err", err)
		} else {
			for _, id := range favVideoIDs {
				favoriteSet[id] = true
			}
		}
	}

	var videoList []*vpb.Video
	for _, video := range videos {
		vc := videoCounts[video.VideoID]
		favoriteCount, commentCount := vc.FavoriteCount, vc.CommentCount
		counts := authorCounts[video.UserID]

		videoProto := &vpb.Video{
			Author: &vpb.User{
				Id:              video.Author.Id,
				Name:            video.Author.Name,
				FollowCount:     counts.FollowCount,
				FollowerCount:   counts.FollowerCount,
				IsFollow:        followed[video.Author.Id],
				Avatar:          video.Author.Avatar,
				BackgroundImage: video.Author.BackgroundImage,
				Signature:       video.Author.Signature,
				TotalFavorited:  counts.TotalFavorited,
				WorkCount:       video.Author.WorkCount,
				FavoriteCount:   counts.FavoriteCount,
			},
			Id:            video.VideoID,
			PlayUrl:       video.PlayURL,
			CoverUrl:      video.CoverURL,
			FavoriteCount: favoriteCount,
			CommentCount:  commentCount,
			IsFavorite:    favoriteSet[video.VideoID],
			Title:         video.Title,
		}

		videoList = append(videoList, videoProto)
	}
	return &vpb.VideoStreamResp{
		StatusCode: errcode.Success,
		StatusMsg:  "success",
		VideoList:  videoList,
		NextTime:   nextTime,
	}, nil
}
