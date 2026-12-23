// favorite.go 实现点赞服务 FavoriteService 的业务逻辑（gRPC 服务端实现）。
//
// 接口（对应 proto favorite.proto）：
//   - FavoriteAction：点赞（action_type=1，调 like）或取消点赞（action_type=2，调 cancelLike）
//   - FavoriteList：查询某用户的喜欢列表（他点赞过的所有视频）
//   - IsFavorite：查询某用户是否点赞了某视频
//
// 一次点赞涉及的数据变化（本项目用 Redis 存计数 + 定时回写 MySQL）：
//
//  1. favorites 表：插入一行 (user_id=点赞者, video_id=视频)
//  2. Redis video:<视频id> Hash：liked=true、favorite（视频点赞数）+1
//  3. Redis user:<点赞者id> Hash：favoriteCount（该用户喜欢数）+1、statusChanged=true
//  4. Redis user:<作者id> Hash：totalFavorited（作者获赞总数）+1、statusChanged=true
//
// 依赖：
//   - global.DB（MySQL）、global.RS（Redis）
//   - dao.Q.Favorite（gorm-gen 生成的 DAO；main 里 dao.SetDefault(global.DB) 注入）
//   - util.*（Redis 计数工具：LikeVideo/UnlikeVideo/IncreaseFavoriteCount/IncreaseTotalFavorited 等）
//
// 注意：本文件写了不少 bug/坏味道（错误覆盖、字段写反、并发 append 竞争、nil 指针隐患等），
// 都在注释里用“注意”标出，详细清单见项目记忆 douyin-bugs-to-fix。
package handler

import (
	"context"
	"demotest/common/constant"
	"demotest/common/errcode"
	util "demotest/common/redisutil"
	vp "demotest/douyin-api/proto/video"
	"demotest/interaction-service/dao"
	"demotest/interaction-service/global"
	"demotest/interaction-service/model"
	"demotest/interaction-service/proto/favorite"
	"errors"
	"fmt"
	gomysql "github.com/go-sql-driver/mysql"
	"go.uber.org/zap"
	"google.golang.org/protobuf/proto"
	"gorm.io/gorm"
	"strconv"
	"time"
)

// FavoriteService 是点赞服务的实现类型（空结构体，无状态）。
// 它通过实现 FavoriteServiceServer 接口的 FavoriteList/IsFavorite/FavoriteAction 被 gRPC 调用。
type FavoriteService struct{}

/*
喜欢列表(❤ ω ❤)
*/

// FavoriteList 查询某个用户的喜欢列表（他点赞过的所有视频）。
//
// 参数：request.UserId（要查谁喜欢列表）、request.Token（当前实现未使用）。
// 返回：FavoriteListResp{StatusCode, StatusMsg, VideoList}。
//
// 流程：
//  1. dao.Q.Favorite 查 favorites 表：WHERE user_id = ?，只取 video_id 列 → 得到该用户点赞过的 video_id 列表
//  2. getVids 去重得到视频 id 数组；GetVideos 批量查 videos 表得到视频信息
//  3. getAuthorIds 收集作者 id 去重；GetUsers 批量查 user 表
//  4. 并发把视频放进 videoMap、把作者信息（带 Redis 计数）放进 authorsMap
//  5. 并发按 favorites 顺序组装 []*vp.Video（IsFavorite=true），每条的 Author 从 authorsMap 取
//  6. 返回 FavoriteListResponse{VideoList, StatusCode:0, StatusMsg:"success"}
//
// 注意：
//   - 这里用了大量 goroutine 池 + sync.Map，但只是做内存 map 填充，属于过度设计；
//   - ids 的 append 在多个 goroutine 中并发执行（getVids/getAuthorIds），存在数据竞争；
//   - 作者信息里的 FollowCount 被赋值两次（followerCount 赋给 FollowCount 后又被 followCount 覆盖），
//     FollowerCount 从来没赋值——字段写反（同 GetUser 的 bug）；
//   - 如果某个视频/作者在 map 里找不到，videoList[i] 保持 nil（返回列表里可能出现空元素）。
func (s *FavoriteService) FavoriteList(ctx context.Context, request *favorite.FavoriteListRequest) (resp *favorite.FavoriteListResponse, err error) {

	global.InfoLogger.Info(constant.FavoriteServiceName,
		zap.String("method", "FavoriteList"),
	)

	// 服务层校验 token：必须已登录；未传 user_id 时默认查当前登录用户自己的喜欢列表
	uidStr := global.RS.Get(request.Token).Val()
	tokenUID, parseErr := strconv.ParseInt(uidStr, 10, 64)
	if uidStr == "" || parseErr != nil || tokenUID <= 0 {
		resp = &favorite.FavoriteListResponse{
			StatusCode: errcode.Unauthorized,
			StatusMsg:  proto.String("请先登录"),
		}
		err = nil
		return
	}
	targetUID := request.UserId
	if targetUID <= 0 {
		targetUID = tokenUID
	}

	// 1) 查 favorites 表，按点赞时间倒序（最近点赞的在前）
	var favorites []*model.Favorite
	if e := global.DB.WithContext(ctx).Table("favorites").
		Where("user_id = ?", targetUID).
		Order("create_time DESC, video_id DESC").
		Find(&favorites).Error; e != nil {
		global.InfoLogger.Error(constant.FavoriteServiceName,
			zap.Int64("userId", targetUID),
			zap.Error(e),
		)
		resp = &favorite.FavoriteListResponse{
			StatusCode: errcode.InternalError,
			StatusMsg:  proto.String("查询喜欢列表失败，请稍后重试"),
		}
		err = nil
		return
	}

	vids := getVids(favorites) // 点赞视频ids（去重）
	videos, err := GetVideos(ctx, vids)
	if err != nil {
		resp = &favorite.FavoriteListResponse{
			StatusCode: errcode.InternalError,
			StatusMsg:  proto.String("查询视频失败，请稍后重试"),
		}
		err = nil
		return
	}
	videoMap := make(map[int64]*model.Video, len(videos))
	for _, v := range videos {
		videoMap[v.VideoID] = v
	}

	authorIds := getAuthorIds(videos)
	authors, err := GetUsers(ctx, authorIds)
	if err != nil {
		resp = &favorite.FavoriteListResponse{
			StatusCode: errcode.InternalError,
			StatusMsg:  proto.String("查询用户失败，请稍后重试"),
		}
		err = nil
		return
	}
	authorsMap := make(map[int64]*vp.User, len(authors))
	authorCounts := util.GetUsersAllUserData(authorIds)
	videoIDs := make([]int64, 0, len(videos))
	for _, v := range videos {
		videoIDs = append(videoIDs, v.VideoID)
	}
	videoCounts := util.GetVideosFavoriteAndCommentCount(videoIDs)
	for _, user := range authors {
		counts := authorCounts[user.ID]
		authorsMap[user.ID] = &vp.User{
			Id:              user.ID,
			Name:            user.Name,
			FollowCount:     counts.FollowCount,
			FollowerCount:   counts.FollowerCount,
			IsFollow:        user.IsFollow,
			Avatar:          user.Avatar,
			BackgroundImage: user.BackgroundImage,
			Signature:       user.Signature,
			TotalFavorited:  counts.TotalFavorited,
			WorkCount:       user.WorkCount,
			FavoriteCount:   counts.FavoriteCount,
		}
	}

	// 4) 按 favorites 的顺序（点赞时间倒序）组装返回的视频列表；缺失的视频/作者跳过，不产生 nil 元素
	videoList := make([]*vp.Video, 0, len(favorites))
	for _, f := range favorites {
		video, ok := videoMap[f.VideoId]
		if !ok {
			global.InfoLogger.Error(constant.FavoriteServiceName,
				zap.Int64("videoId", f.VideoId), zap.String("msg", "喜欢列表中的视频不存在，跳过"))
			continue
		}
		author, ok := authorsMap[video.UserID]
		if !ok {
			global.InfoLogger.Error(constant.FavoriteServiceName,
				zap.Int64("authorId", video.UserID), zap.String("msg", "喜欢列表视频的作者不存在，跳过"))
			continue
		}
		vc := videoCounts[video.VideoID]
		videoList = append(videoList, &vp.Video{
			Id:            video.VideoID,
			Author:        author,
			PlayUrl:       video.PlayURL,
			CoverUrl:      video.CoverURL,
			FavoriteCount: vc.FavoriteCount,
			CommentCount:  vc.CommentCount,
			IsFavorite:    true, // 喜欢列表里的视频当然都点过赞
			Title:         video.Title,
		})
	}

	resp = &favorite.FavoriteListResponse{
		VideoList:  videoList,
		StatusCode: errcode.Success,
		StatusMsg:  proto.String(constant.SuccessMsg),
	}

	return
}

// IsFavorite 是否点赞视频（gRPC 方法，按约定实现 FavoriteServiceServer 接口）。
// 成功（查询到true/未查询到false）StatusCode=0；数据库错误返回 IsFavoriteErrCode(504)。
func (s *FavoriteService) IsFavorite(ctx context.Context, req *favorite.IsFavoriteRequest) (resp *favorite.IsFavoriteResponse, err error) {
	resp, err = isFavorite(ctx, req)
	if err != nil {
		global.InfoLogger.Error(constant.FavoriteServiceName,
			zap.Int64("videoId", req.VideoId),
			zap.Int64("userId", req.UserId),
			zap.String("msg", "判断是否点赞错误"),
			zap.Error(err),
		)

		resp = &favorite.IsFavoriteResponse{
			StatusCode: errcode.InternalError,
			IsFavorite: false,
		}
		err = nil
		return
	}
	return
}

// FavoriteAction 点赞、取消点赞操作（gRPC 方法）。
//
// 请求字段：UserId（操作者）、VideoId（目标视频）、ActionType（1=点赞，2=取消点赞）。
//
// 流程：
//  1. 用 util.GetVideoFavoriteAndCommentCount(VideoId) 确认视频存在
//  2. 用 util.GetUserAllUserData(UserId) 确认用户存在
//  3. action_type==1 → like(ctx, uid, vid)；==2 → cancelLike(ctx, uid, vid)；其它值 → 参数错误
//
// 注意：
//   - 请求里没有 Token 字段（proto FavoriteActionRequest 只有 UserId/VideoId/ActionType），
//     当前用户 id 是 HTTP 层 API 通过 token 查 Redis 得到后填进 UserId 的；
//   - 各种业务失败都返回 resp+nil（error 置 nil），成功时返回 StatusCode:0/StatusMsg:"success"。
func (s *FavoriteService) FavoriteAction(ctx context.Context, req *favorite.FavoriteActionRequest) (resp *favorite.FavoriteActionResponse, err error) {
	global.InfoLogger.Info(constant.FavoriteServiceName,
		zap.String("method", "FavoriteAction"),
	)

	// 参数校验：视频 id、用户 id 必须为正数
	if req.VideoId <= 0 || req.UserId <= 0 {
		resp = &favorite.FavoriteActionResponse{
			StatusCode: errcode.BadRequest,
			StatusMsg:  proto.String("参数错误"),
		}
		err = nil
		return
	}

	//视频是否存在
	// GetVideoFavoriteAndCommentCount 读 Redis video:<id> Hash（不存在则回退 MySQL）；
	// 返回 (点赞数, 评论数, error)
	_, _, err = util.GetVideoFavoriteAndCommentCount(req.VideoId)
	if err != nil {
		global.InfoLogger.Error(constant.VideoExistErrMsg,
			zap.String("Msg", "视频不存在"),
			zap.Int64("videoId", req.VideoId),
			zap.Error(err),
		)
		resp = &favorite.FavoriteActionResponse{
			StatusCode: errcode.NotFound,
			StatusMsg:  proto.String("视频不存在"),
		}
		err = nil
		return
	}
	//用户是否存在
	// GetUserAllUserData 从 Redis user:<id> Hash 读 4 个计数（不存在则回退 MySQL）；
	// 返回 (totalFavorited, favoriteCount, followerCount, followCount, error)
	_, _, _, _, err = util.GetUserAllUserData(req.UserId)
	if err != nil {
		global.InfoLogger.Error(constant.UserExistErrMsg,
			zap.String("Msg", "用户不存在"),
			zap.Int64("userId", req.UserId),
			zap.Error(err),
		)
		resp = &favorite.FavoriteActionResponse{
			StatusCode: errcode.NotFound,
			StatusMsg:  proto.String("用户不存在"),
		}
		err = nil
		return
	}

	if req.ActionType == 1 {
		// 点赞
		resp, err = like(ctx, req.UserId, req.VideoId)
	} else if req.ActionType == 2 {
		// 取消点赞
		resp, err = cancelLike(ctx, req.UserId, req.VideoId)
	} else {
		// 其它 action_type 一律算参数非法
		global.InfoLogger.Error(constant.FavoriteServiceName,
			zap.Int64("videoId", req.VideoId),
			zap.Int64("UserId", req.UserId),
			zap.Int32("ActionType", req.ActionType),
			zap.String("Msg", "ActionType非法"),
		)

		resp = &favorite.FavoriteActionResponse{
			StatusCode: errcode.BadRequest,
			StatusMsg:  proto.String("action_type 参数错误"),
		}
		err = nil
		return
	}
	return
}

// like 执行点赞的具体逻辑（uid=点赞者，vid=视频 id）。
//
// 步骤：
//  1. 查 favorites 表是否已有 (uid, vid) 记录 → 有则“重复点赞”，返回错误码
//  2. 插入 favorites 记录：dao.Q.Favorite.Create(&model.Favorite{UserId: uid, VideoId: vid})
//  3. 更新 Redis 计数：
//     - util.LikeVideo(vid)：video:<vid> Hash 的 liked=true、favorite +1
//     - util.IncreaseFavoriteCount(uid)：user:<uid> Hash 的 favoriteCount +1（点赞者的喜欢数）
//     - util.IncreaseTotalFavorited(作者id)：user:<作者id> Hash 的 totalFavorited +1（作者的获赞数）
//  4. 成功返回 StatusCode:0, StatusMsg:"success"
//
// 注意（bug）：
//   - 第 2 步和第 3 步里的四次赋值全都写成 `err = ...`，前面的 err 会被后面的覆盖，
//     只有最后一次 IncreaseTotalFavorited 的 err 会被检查——插入记录失败、LikeVideo 失败等都检测不到；
//   - 第 1 步的判断 `if !errors.Is(err, gorm.ErrRecordNotFound)`：
//     记录不存在时 err == ErrRecordNotFound → 条件 false → 可以点赞；记录存在时 err == nil → 条件 true → 判为重复点赞；
//     但若查询发生其它 DB 错误也会被误判为“重复点赞”；
//   - `GetVideo(vid).Author.Id`：GetVideo 如果查不到作者，Author 是 nil，这里会空指针 panic（潜在问题）。
//
// isDuplicateKeyErr 判断是否 MySQL 唯一键冲突错误（错误码 1062 Duplicate entry）。
func isDuplicateKeyErr(err error) bool {
	var mysqlErr *gomysql.MySQLError
	return errors.As(err, &mysqlErr) && mysqlErr.Number == 1062
}

func like(ctx context.Context, uid int64, vid int64) (resp *favorite.FavoriteActionResponse, err error) {
	fail := func(code int32, msg string) {
		resp = &favorite.FavoriteActionResponse{
			StatusCode: code,
			StatusMsg:  proto.String(msg),
		}
		err = nil
	}

	// 1. 查是否已点赞：err==nil 表示已有记录（重复点赞）；ErrRecordNotFound 才可以点赞
	_, err = dao.Q.Favorite.
		Where(dao.Favorite.UserId.Eq(uid), dao.Favorite.VideoId.Eq(vid)).First()
	if err == nil {
		global.InfoLogger.Error(constant.FavoriteServiceName,
			zap.Int64("videoId", vid), zap.Int64("UserId", uid), zap.String("msg", "重复点赞"))
		fail(errcode.BadRequest, "重复点赞")
		return
	}
	if !errors.Is(err, gorm.ErrRecordNotFound) {
		global.InfoLogger.Error(constant.FavoriteServiceName,
			zap.Int64("videoId", vid), zap.Int64("UserId", uid),
			zap.String("msg", "查询点赞记录失败"), zap.Error(err))
		fail(errcode.InternalError, "查询点赞记录失败，请稍后重试")
		return
	}

	// 2. 先查视频及作者信息（失败则不写库、不改计数）
	videoInfo, err := GetVideo(vid)
	if err != nil {
		global.InfoLogger.Error(constant.FavoriteServiceName,
			zap.Int64("videoId", vid), zap.Int64("UserId", uid),
			zap.String("Msg", "点赞失败：查询视频信息失败"), zap.Error(err))
		fail(errcode.InternalError, "查询视频信息失败，请稍后重试")
		return
	}

	// 3. 插入 favorites 关系行；并发情况下唯一键冲突（1062）视为重复点赞
	if createErr := dao.Q.Favorite.Create(&model.Favorite{
		UserId:     uid,
		VideoId:    vid,
		CreateTime: time.Now().UnixMilli(),
	}); createErr != nil {
		if isDuplicateKeyErr(createErr) {
			global.InfoLogger.Error(constant.FavoriteServiceName,
				zap.Int64("videoId", vid), zap.Int64("UserId", uid), zap.String("msg", "重复点赞（并发）"))
			fail(errcode.BadRequest, "重复点赞")
		} else {
			global.InfoLogger.Error(constant.FavoriteServiceName,
				zap.Int64("videoId", vid), zap.Int64("UserId", uid),
				zap.String("msg", "插入点赞记录失败"), zap.Error(createErr))
			fail(errcode.InternalError, "插入点赞记录失败，请稍后重试")
		}
		return
	}

	// 4. 依次更新 Redis 三个计数，任一步失败都尽力回滚前面已做的修改
	rollbackFavorite := func() {
		if _, derr := dao.Q.Favorite.Unscoped().
			Where(dao.Favorite.UserId.Eq(uid), dao.Favorite.VideoId.Eq(vid)).Delete(); derr != nil {
			global.InfoLogger.Error(constant.FavoriteServiceName,
				zap.Int64("videoId", vid), zap.Int64("UserId", uid),
				zap.String("Msg", "回滚点赞记录失败"), zap.Error(derr))
		}
	}

	if e := util.LikeVideo(vid); e != nil {
		global.InfoLogger.Error(constant.FavoriteServiceName,
			zap.Int64("videoId", vid), zap.Int64("UserId", uid),
			zap.String("Msg", "点赞失败：更新视频点赞数失败"), zap.Error(e))
		rollbackFavorite()
		fail(errcode.InternalError, "更新视频点赞数失败")
		return
	}
	if e := util.IncreaseFavoriteCount(uid); e != nil {
		global.InfoLogger.Error(constant.FavoriteServiceName,
			zap.Int64("videoId", vid), zap.Int64("UserId", uid),
			zap.String("Msg", "点赞失败：更新用户喜欢数失败"), zap.Error(e))
		_ = util.UnlikeVideo(vid)
		rollbackFavorite()
		fail(errcode.InternalError, "更新用户喜欢数失败")
		return
	}
	if e := util.IncreaseTotalFavorited(videoInfo.Author.Id); e != nil {
		global.InfoLogger.Error(constant.FavoriteServiceName,
			zap.Int64("videoId", vid), zap.Int64("UserId", uid),
			zap.String("Msg", "点赞失败：更新作者获赞数失败"), zap.Error(e))
		_ = util.DecreaseFavoriteCount(uid)
		_ = util.UnlikeVideo(vid)
		rollbackFavorite()
		fail(errcode.InternalError, "更新作者获赞数失败")
		return
	}

	resp = &favorite.FavoriteActionResponse{
		StatusCode: errcode.Success,
		StatusMsg:  proto.String(constant.SuccessMsg),
	}
	return
}

// cancelLike 执行取消点赞的具体逻辑（uid=操作者，vid=视频 id）。
//
// 步骤：
//  1. 查 favorites 表是否已点赞：没有记录 → 返回错误码（“未点赞”）
//  2. 删除 favorites 记录：dao.Q.Favorite.Unscoped().Where(...).Delete()
//     （Unscoped 是 GORM 的“跳过软删除过滤”选项；Favorite 表没有 DeletedAt，写不写效果一样）
//  3. 更新 Redis 计数：
//     - util.UnlikeVideo(vid)：video:<vid> favorite -1、liked=true（脏标记）
//     - util.DecreaseTotalFavorited(作者id)：作者获赞总数 -1
//     - util.DecreaseFavoriteCount(uid)：点赞者的喜欢数 -1
//  4. 成功返回 StatusCode:0, StatusMsg:"success"
//
// 注意：和 like 一样，四步的 err 都被后面覆盖，只有最后一次 DecreaseFavoriteCount 的 err 会被检查；
// 另外第 1 步用 `if err != nil` 判断“未点赞”，会把任何数据库错误都当成未点赞返回。
func cancelLike(ctx context.Context, uid int64, vid int64) (resp *favorite.FavoriteActionResponse, err error) {
	fail := func(code int32, msg string) {
		resp = &favorite.FavoriteActionResponse{
			StatusCode: code,
			StatusMsg:  proto.String(msg),
		}
		err = nil
	}

	// 1. 查是否已点赞：没记录=未点赞；其他错误单独处理
	//    保留原记录，供后续回滚时原样恢复（含原 create_time）
	fav, firstErr := dao.Q.Favorite.
		Where(dao.Favorite.UserId.Eq(uid), dao.Favorite.VideoId.Eq(vid)).First()
	if firstErr != nil {
		if errors.Is(firstErr, gorm.ErrRecordNotFound) {
			global.InfoLogger.Error(constant.FavoriteServiceName,
				zap.Int64("videoId", vid), zap.Int64("UserId", uid), zap.String("msg", "未点赞"))
			fail(errcode.BadRequest, "未点赞")
			return
		}
		global.InfoLogger.Error(constant.FavoriteServiceName,
			zap.Int64("videoId", vid), zap.Int64("UserId", uid),
			zap.String("msg", "查询点赞记录失败"), zap.Error(firstErr))
		fail(errcode.InternalError, "查询点赞记录失败")
		return
	}

	// 2. 查视频作者信息
	videoInfo, err := GetVideo(vid)
	if err != nil {
		global.InfoLogger.Error(constant.FavoriteServiceName,
			zap.Int64("videoId", vid), zap.Int64("UserId", uid),
			zap.String("Msg", "取消点赞失败：查询视频信息失败"), zap.Error(err))
		fail(errcode.InternalError, "查询视频信息失败")
		return
	}

	// 3. 删除点赞关系行（无软删除字段，不需要 Unscoped）；检查影响行数
	rows, delErr := dao.Q.Favorite.
		Where(dao.Favorite.UserId.Eq(uid), dao.Favorite.VideoId.Eq(vid)).
		Delete()
	if delErr != nil {
		global.InfoLogger.Error(constant.FavoriteServiceName,
			zap.Int64("videoId", vid), zap.Int64("UserId", uid),
			zap.String("msg", "删除点赞记录失败"), zap.Error(delErr))
		fail(errcode.InternalError, "删除点赞记录失败")
		return
	}
	if rows.RowsAffected == 0 {
		// 并发情况下已被其他请求取消
		fail(errcode.BadRequest, "未点赞")
		return
	}

	// 4. 依次更新 Redis 计数，任一步失败都尽力把已做的 Redis 计数和 MySQL 点赞记录回滚
	restoreFavorite := func() {
		if rerr := dao.Q.Favorite.Create(fav); rerr != nil {
			global.InfoLogger.Error(constant.FavoriteServiceName,
				zap.Int64("videoId", vid), zap.Int64("UserId", uid),
				zap.String("msg", "取消点赞回滚失败：恢复点赞记录失败"), zap.Error(rerr))
		}
	}
	if e := util.UnlikeVideo(vid); e != nil {
		global.InfoLogger.Error(constant.FavoriteServiceName,
			zap.Int64("videoId", vid), zap.Int64("UserId", uid),
			zap.String("msg", "取消点赞失败：更新视频点赞数失败"), zap.Error(e))
		restoreFavorite()
		fail(errcode.InternalError, "更新视频点赞数失败")
		return
	}
	if e := util.DecreaseTotalFavorited(videoInfo.Author.Id); e != nil {
		global.InfoLogger.Error(constant.FavoriteServiceName,
			zap.Int64("videoId", vid), zap.Int64("UserId", uid),
			zap.String("msg", "取消点赞失败：更新作者获赞数失败"), zap.Error(e))
		if re := util.IncreaseTotalFavorited(videoInfo.Author.Id); re != nil {
			global.InfoLogger.Error(constant.FavoriteServiceName,
				zap.Int64("userId", videoInfo.Author.Id), zap.String("msg", "取消点赞回滚失败：恢复作者获赞数失败"), zap.Error(re))
		}
		restoreFavorite()
		fail(errcode.InternalError, "更新作者获赞数失败")
		return
	}
	if e := util.DecreaseFavoriteCount(uid); e != nil {
		global.InfoLogger.Error(constant.FavoriteServiceName,
			zap.Int64("videoId", vid), zap.Int64("UserId", uid),
			zap.String("msg", "取消点赞失败：更新用户喜欢数失败"), zap.Error(e))
		if re := util.IncreaseFavoriteCount(uid); re != nil {
			global.InfoLogger.Error(constant.FavoriteServiceName,
				zap.Int64("userId", uid), zap.String("msg", "取消点赞回滚失败：恢复用户喜欢数失败"), zap.Error(re))
		}
		if re := util.IncreaseTotalFavorited(videoInfo.Author.Id); re != nil {
			global.InfoLogger.Error(constant.FavoriteServiceName,
				zap.Int64("userId", videoInfo.Author.Id), zap.String("msg", "取消点赞回滚失败：恢复作者获赞数失败"), zap.Error(re))
		}
		restoreFavorite()
		fail(errcode.InternalError, "更新用户喜欢数失败")
		return
	}

	resp = &favorite.FavoriteActionResponse{
		StatusCode: errcode.Success,
		StatusMsg:  proto.String(constant.SuccessMsg),
	}
	return
}

// GetVideo 按视频 id 查视频信息并转成 vp.Video，附带点赞/评论计数和作者资料。
// 出错时返回 error（不再返回空对象让调用方空指针 panic）。
func GetVideo(vid int64) (*vp.Video, error) {
	var video model.Video
	if err := global.DB.Table("videos").Where("video_id = ?", vid).First(&video).Error; err != nil {
		global.InfoLogger.Error(constant.FavoriteServiceName,
			zap.String("Msg", "查询视频失败"),
			zap.Int64("videoId", vid),
			zap.Error(err),
		)
		return nil, fmt.Errorf("查询视频失败: %w", err)
	}

	videoRet := &vp.Video{
		Id:       video.VideoID,
		CoverUrl: video.CoverURL,
		Title:    video.Title,
		PlayUrl:  video.PlayURL,
	}

	// 获取点赞数和评论数（注意返回顺序：点赞数, 评论数, err）
	favoriteCount, commentCount, err := util.GetVideoFavoriteAndCommentCount(vid)
	if err != nil {
		global.InfoLogger.Error(constant.FavoriteServiceName,
			zap.String("Msg", "获取视频commentCount、favoriteCount失败"),
			zap.Int64("videoId", vid),
			zap.Error(err),
		)
	} else {
		videoRet.FavoriteCount = favoriteCount
		videoRet.CommentCount = commentCount
	}

	// 查作者资料并填进 Author 子结构
	user, err := GetUser(video.UserID)
	if err != nil {
		global.InfoLogger.Error(constant.FavoriteServiceName,
			zap.Int64("UserId", video.UserID),
			zap.Error(err),
		)
		return nil, fmt.Errorf("查询视频作者失败: %w", err)
	}
	videoRet.Author = &vp.User{
		Id:              user.ID,
		Name:            user.Name,
		WorkCount:       user.WorkCount,
		Signature:       user.Signature,
		IsFollow:        user.IsFollow,
		BackgroundImage: user.BackgroundImage,
		Avatar:          user.Avatar,
	}

	return videoRet, nil
}

// getVids 从点赞记录里提取不重复的 video_id 列表（用于后面批量查视频）。
// 纯内存去重，顺序遍历 + map 即可，不需要开 goroutine（避免并发 append 数据竞争）。
func getVids(favorites []*model.Favorite) []int64 {
	seen := make(map[int64]struct{}, len(favorites))
	ids := make([]int64, 0, len(favorites))
	for _, f := range favorites {
		if _, ok := seen[f.VideoId]; !ok {
			seen[f.VideoId] = struct{}{}
			ids = append(ids, f.VideoId)
		}
	}
	return ids
}

// GetVideos 按视频 id 列表批量查询 videos 表：SELECT * FROM videos WHERE video_id IN (...)。
// 查询失败时返回 error；空列表直接返回空切片，不执行 SQL。
func GetVideos(ctx context.Context, ids []int64) ([]*model.Video, error) {
	if len(ids) == 0 {
		return []*model.Video{}, nil
	}
	var videos []*model.Video
	if err := global.DB.WithContext(ctx).Table("videos").Where("video_id IN ?", ids).Find(&videos).Error; err != nil {
		global.InfoLogger.Error(constant.FavoriteServiceName,
			zap.String("Videos", fmt.Sprintf("%+v", ids)),
			zap.Error(err),
		)
		return nil, err
	}
	return videos, nil
}

// getAuthorIds 从视频列表里提取不重复的作者（user_id）列表（顺序遍历 + map 去重）。
func getAuthorIds(videos []*model.Video) []int64 {
	seen := make(map[int64]struct{}, len(videos))
	ids := make([]int64, 0, len(videos))
	for _, v := range videos {
		if _, ok := seen[v.UserID]; !ok {
			seen[v.UserID] = struct{}{}
			ids = append(ids, v.UserID)
		}
	}
	return ids
}

// GetUser 按 id 查用户（MySQL user 表），并补上 Redis 里的 4 项计数。
func GetUser(uid int64) (*model.User, error) {
	var user model.User
	err := global.DB.Table("user").Where("id = ?", uid).First(&user).Error
	if err != nil {
		if errors.Is(err, gorm.ErrRecordNotFound) {
			return nil, errors.New("用户不存在")
		}
		global.InfoLogger.Error(constant.FavoriteServiceName,
			zap.Int64("uid", uid), zap.Error(err), zap.String("msg", "查询用户失败"))
		return nil, fmt.Errorf("查询用户失败: %w", err)
	}

	// 从 Redis/MySQL 取 4 项计数：totalFavorited, favoriteCount, followerCount, followCount
	totalFavorited, favoriteCount, followerCount, followCount, err := util.GetUserAllUserData(user.ID)
	if err != nil {
		global.InfoLogger.Error(constant.FavoriteServiceName,
			zap.Int64("uid", uid), zap.Error(err), zap.String("msg", "读取用户计数失败"))
	}
	user.TotalFavorited = totalFavorited
	user.FavoriteCount = favoriteCount
	user.FollowerCount = followerCount // 粉丝数
	user.FollowCount = followCount     // 关注数
	return &user, nil
}

// isFavorite 查询某用户是否点赞了某视频（小写辅助函数，由 FavoriteService.IsFavorite 调用）。
//
// 逻辑：
//  1. dao.Q.Favorite 查 (user_id, video_id) 是否有记录：First() 返回 error
//  2. 查到了（err == nil）→ IsFavorite = true；没查到（gorm.ErrRecordNotFound）→ IsFavorite = false
//  3. 如果 err 是非 ErrRecordNotFound 的数据库错误 → 打日志并把 StatusCode 设为 IsFavoriteErrCode
//
// 注意：初始化 resp 时 StatusCode 为 0；对于“没找到”的情况 StatusCode 仍是 0，只有真正的 DB 错误才改码。
func isFavorite(ctx context.Context, req *favorite.IsFavoriteRequest) (resp *favorite.IsFavoriteResponse, err error) {

	global.InfoLogger.Info(constant.FavoriteServiceName,
		zap.String("method", "IsFavorite"),
	)

	_, err = dao.Q.Favorite.
		Where(dao.Favorite.UserId.Eq(req.UserId), dao.Favorite.VideoId.Eq(req.VideoId)).First()

	resp = &favorite.IsFavoriteResponse{
		StatusCode: errcode.Success,
		IsFavorite: err == nil, // err 为 nil 说明查到了记录 → 点过赞
	}

	if err != nil && !errors.Is(err, gorm.ErrRecordNotFound) {
		// 不是“记录不存在”，而是真的数据库错误
		global.InfoLogger.Error(constant.FavoriteServiceName,
			zap.Int64("videoId", req.VideoId),
			zap.Int64("UserId", req.UserId),
			zap.Error(err),
		)
		resp.StatusCode = errcode.InternalError
	}

	return
}
