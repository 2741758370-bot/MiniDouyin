// comment.go 实现评论服务 CommentService 的业务逻辑（gRPC 服务端实现）。
//
// 接口（对应 proto comment.proto）：
//   - CommentList：按 video_id 查该视频的评论列表（每条评论带上评论者用户信息）
//   - CommentAction：action_type=1 发评论；action_type=2 删评论（只能删自己的评论）
//
// 依赖：
//   - global.DB（MySQL，GORM）、global.RS（Redis）
//   - dao.Q.Comment（gorm-gen 生成的数据访问对象，通过 dao.SetDefault(global.DB) 初始化）
//   - redisutil.GetVideoFavoriteAndCommentCount / AddComment / DelComment（读/改 Redis 计数）
//   - userServiceClient（包级变量，init 中连 base-service 8887 的 pb.UserServiceClient；本文件当前未实际使用它）
//
// 注意：本文件里的 error 处理、并发写法有不少问题（已记入待修 bug 清单），阅读时留意注释里的“注意”。
package handler

import (
	"context"
	"demotest/common/constant"
	"demotest/common/errcode"
	redisutil "demotest/common/redisutil"
	pb "demotest/douyin-api/proto/user"
	"demotest/douyin-api/util"
	"demotest/interaction-service/dao"
	"demotest/interaction-service/global"
	"demotest/interaction-service/model"
	"demotest/interaction-service/proto/comment"
	"errors"
	"fmt"
	"go.uber.org/zap"
	"google.golang.org/protobuf/proto"
	"gorm.io/gorm"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"
)

// maxCommentLength 评论内容最大字符数（按 rune 计）。
const maxCommentLength = 500

// CommentService 是评论服务的实现类型（空结构体，无状态）。
// 它通过实现 CommentServiceServer 接口的方法（CommentList/CommentAction）被 gRPC 调用。
type CommentService struct {
}

// CommentList 查询某个视频的评论列表。
//
// 参数：request.VideoId（要查的视频 id），request.Token（可选，当前实现未使用）。
// 返回：CommentListResp{StatusCode, StatusMsg, CommentList}。
//
// 流程：
//  1. 先用 redisutil.GetVideoFavoriteAndCommentCount(videoId) 确认视频存在（顺带从 Redis 取点赞/评论数）
//  2. dao.Q.Comment.WithContext(ctx).Where(video_id = ?).Find() 查 comments 表（GORM 会自动排除软删除的评论）
//  3. 收集评论者的 user_id 去重 → 批量查 user 表 → 构造 userMap
//  4. 把每条评论组装成 *comment.Comment（id、评论者 User、Content、CreateDate 格式化为完整日期时间）
//  5. 返回 CommentListResp{StatusCode:0, StatusMsg:"success", CommentList}
func (c *CommentService) CommentList(ctx context.Context, request *comment.CommentListRequest) (resp *comment.CommentListResponse, err error) {

	global.InfoLogger.Info(constant.CommentServiceName,
		zap.String("method", "CommentList"),
	)

	//视频是否存在
	// GetVideoFavoriteAndCommentCount 返回 (点赞数, 评论数, error)；这里只要 error（用来判断视频是否存在）
	_, _, err = redisutil.GetVideoFavoriteAndCommentCount(request.VideoId)
	if err != nil {
		global.InfoLogger.Error(constant.VideoNotExist,
			zap.Int64("videoId", request.VideoId),
			zap.Error(err),
		)

		resp = &comment.CommentListResponse{
			CommentList: nil,
			StatusCode:  errcode.NotFound,
			StatusMsg:   proto.String("视频不存在"),
		}
		return
	}

	var comments []*model.Comment

	// 用 gorm-gen 生成的 DAO 查 comments 表：
	//   dao.Q.Comment 是全局 Query 对象里的 Comment 查询器（由 dao.SetDefault 注入 global.DB）
	//   WithContext(ctx) 把 gRPC 的 ctx 传进去（可用于超时/取消）
	//   Where(dao.Q.Comment.VideoId.Eq(...)) 是类型安全的条件构造（等价 video_id = ?）
	//   Find() 返回 ([]*model.Comment, error)
	// 注意：model.Comment 有 DeletedAt（gorm.DeletedAt），GORM 自动加 deleted_at IS NULL，软删除的评论不会查出；
	//       查询没有 Order，评论顺序不保证（前端期望按时间倒序的话这里没做到）。
	comments, err = dao.Q.Comment.
		WithContext(ctx).
		Where(dao.Q.Comment.VideoId.Eq(request.VideoId)).
		Find()

	if err != nil {
		global.InfoLogger.Error(constant.CommentServiceName,
			zap.Int64("vid", request.VideoId),
			zap.Error(err),
		)
		return &comment.CommentListResponse{
			StatusCode:  errcode.InternalError,
			StatusMsg:   proto.String("查询评论列表失败，请稍后重试"),
			CommentList: nil,
		}, nil
	}

	// 从评论里收集不重复的评论者 id，再批量查 user 表
	uids := getUids(comments)
	users, err := GetUsers(ctx, uids)
	if err != nil {
		return &comment.CommentListResponse{
			StatusCode:  errcode.InternalError,
			StatusMsg:   proto.String("查询评论用户失败，请稍后重试"),
			CommentList: nil,
		}, nil
	}

	// 当前登录用户（token 可选）：用于计算评论者的 IsFollow
	var viewerID int64
	if request.Token != "" {
		if uidStr, e := global.RS.Get(request.Token).Result(); e == nil && uidStr != "" {
			if uid, e2 := strconv.ParseInt(uidStr, 10, 64); e2 == nil && uid > 0 {
				viewerID = uid
			}
		}
	}

	// 批量查询当前登录用户关注了哪些评论者
	userIDs := make([]int64, 0, len(users))
	for _, u := range users {
		userIDs = append(userIDs, u.ID)
	}
	followed := make(map[int64]bool)
	if viewerID > 0 && len(userIDs) > 0 {
		var followedIDs []int64
		if e := global.DB.WithContext(ctx).Table("attention").
			Where("user_id = ? AND to_user_id IN ?", viewerID, userIDs).
			Pluck("to_user_id", &followedIDs).Error; e != nil {
			global.InfoLogger.Error(constant.CommentServiceName,
				zap.Int64("viewerID", viewerID), zap.Error(e),
				zap.String("msg", "查询关注关系失败"))
		} else {
			for _, id := range followedIDs {
				followed[id] = true
			}
		}
	}

	// 评论者资料：计数取 Redis 实时值（一次 Pipeline 批量读取），WorkCount 取 DB，IsFollow 按当前登录用户计算
	userCounts := redisutil.GetUsersAllUserData(userIDs)
	pbUsers := make(map[int64]*pb.User, len(users))
	for _, u := range users {
		counts := userCounts[u.ID]
		pbUsers[u.ID] = &pb.User{
			Id:              u.ID,
			Name:            u.Name,
			FollowCount:     counts.FollowCount,
			FollowerCount:   counts.FollowerCount,
			IsFollow:        followed[u.ID],
			Avatar:          u.Avatar,
			BackgroundImage: u.BackgroundImage,
			Signature:       u.Signature,
			TotalFavorited:  counts.TotalFavorited,
			WorkCount:       u.WorkCount,
			FavoriteCount:   counts.FavoriteCount,
		}
	}

	// 顺序组装评论列表；评论者缺失时跳过并记日志
	commentList := make([]*comment.Comment, 0, len(comments))
	for _, cmt := range comments {
		user, ok := pbUsers[cmt.UserId]
		if !ok {
			global.InfoLogger.Error(constant.CommentServiceName,
				zap.Int64("userId", cmt.UserId),
				zap.String("msg", "评论者不存在，跳过该评论"))
			continue
		}
		commentList = append(commentList, &comment.Comment{
			Id:         cmt.CommentId,
			User:       user,
			Content:    cmt.Content,
			CreateDate: formatCommentDate(cmt.CreateDate),
		})
	}

	resp = &comment.CommentListResponse{
		StatusCode:  errcode.Success,
		StatusMsg:   proto.String(constant.SuccessMsg),
		CommentList: commentList,
	}
	return
}

// CommentAction 评论操作：发评论（action_type=1）或删评论（action_type=2）。
//
// 请求字段（来自 proto CommentActionRequest）：
//
//	Token       string  当前用户 token（本函数里没有用它查登录态，用户 id 是 request.UserId 直接传进来的）
//	VideoId     int64   目标视频 id
//	ActionType  int64   1=发布评论，2=删除评论
//	CommentText *string 发评论时的内容（指针字段，action_type=1 时必须非 nil）
//	CommentId   *string 删评论时的评论 id 字符串（指针字段，action_type=2 时必须非 nil）
//
// 流程：
//  1. 确认视频存在（GetVideoFavoriteAndCommentCount）
//  2. 按 request.UserId 查用户信息（GetUser），构造 pb.User（供 addComment 回显评论者）
//  3. 根据 action_type 分发到 addComment / deleteComment
func (c *CommentService) CommentAction(ctx context.Context, request *comment.CommentActionRequest) (resp *comment.CommentActionResponse, err error) {

	global.InfoLogger.Info(constant.CommentServiceName,
		zap.String("method", "CommentAction"),
	)

	// 服务层校验 token：必须已登录，且请求中的 UserId 必须与 token 对应用户一致（防伪造）
	uidStr, err := global.RS.Get(request.Token).Result()
	if err != nil || uidStr == "" {
		return &comment.CommentActionResponse{
			StatusCode: errcode.Unauthorized,
			StatusMsg:  proto.String("请先登录"),
		}, nil
	}
	tokenUID, err := strconv.ParseInt(uidStr, 10, 64)
	if err != nil || tokenUID <= 0 {
		return &comment.CommentActionResponse{
			StatusCode: errcode.Unauthorized,
			StatusMsg:  proto.String("请先登录"),
		}, nil
	}
	if request.UserId != 0 && request.UserId != tokenUID {
		return &comment.CommentActionResponse{
			StatusCode: errcode.Forbidden,
			StatusMsg:  proto.String("无权操作"),
		}, nil
	}
	request.UserId = tokenUID

	//视频是否存在
	_, _, err = redisutil.GetVideoFavoriteAndCommentCount(request.VideoId)
	if err != nil {
		global.InfoLogger.Error(constant.VideoExistErrMsg,
			zap.Int64("videoId", request.VideoId),
			zap.Error(err),
		)

		resp = &comment.CommentActionResponse{
			StatusCode: errcode.NotFound,
			StatusMsg:  proto.String("视频不存在"),
		}
		err = nil
		return
	}

	//用户不存在打印和保存日志并返回
	// GetUser 返回 (*model.User, error)：从 MySQL user 表查用户，并补上 Redis 里的计数
	u, err := GetUser(request.UserId)

	if err != nil {
		global.InfoLogger.Error(constant.CommentServiceName,
			zap.Int64("uid", request.UserId),
			zap.Error(err),
		)
		// 业务失败统一返回 resp + nil（与其它分支一致），不把内部错误作为 RPC error 抛给上层
		return &comment.CommentActionResponse{
			StatusCode: errcode.InternalError,
			StatusMsg:  proto.String("查询用户失败，请稍后重试"),
		}, nil
	}

	actionType := request.ActionType

	// 把数据库模型 *model.User 转成 pb.User（给 addComment 回显用）
	user := &pb.User{}

	user.Id = u.ID
	user.Avatar = u.Avatar
	user.FavoriteCount = u.FavoriteCount
	user.BackgroundImage = u.BackgroundImage
	user.Signature = u.Signature
	user.IsFollow = u.IsFollow
	user.FollowCount = u.FollowCount // 关注数
	user.Name = u.Name
	user.WorkCount = u.WorkCount
	user.TotalFavorited = u.TotalFavorited
	user.FollowerCount = u.FollowerCount // 粉丝数

	if actionType == 1 {
		// 发评论：指针字段必须非 nil 且内容非空，防止直接 gRPC 调用时解引用 panic
		if request.CommentText == nil || strings.TrimSpace(*request.CommentText) == "" {
			return &comment.CommentActionResponse{
				StatusCode: errcode.BadRequest,
				StatusMsg:  proto.String("评论内容不能为空"),
			}, nil
		}
		content := strings.TrimSpace(*request.CommentText)
		if utf8.RuneCountInString(content) > maxCommentLength {
			return &comment.CommentActionResponse{
				StatusCode: errcode.BadRequest,
				StatusMsg:  proto.String("评论内容不能超过500字"),
			}, nil
		}
		// 服务层敏感词校验（防绕过 API 中间件直接调用 gRPC）
		if util.WorldFilter == nil {
			global.InfoLogger.Error(constant.CommentServiceName,
				zap.String("msg", "敏感词过滤器未初始化"))
			return &comment.CommentActionResponse{
				StatusCode: errcode.InternalError,
				StatusMsg:  proto.String("敏感词过滤器不可用"),
			}, nil
		}
		if res := util.WorldFilter.FindWordsNoUserId(content); len(res.Words) != 0 {
			global.InfoLogger.Error(constant.CommentServiceName,
				zap.Int64("userId", request.UserId),
				zap.String("content", content),
				zap.Strings("words", res.Words),
				zap.String("msg", "评论内容含有敏感信息"))
			return &comment.CommentActionResponse{
				StatusCode: errcode.BadRequest,
				StatusMsg:  proto.String("内容含有敏感信息！"),
			}, nil
		}
		resp, err = addComment(ctx, request.VideoId, user, content)
	} else if actionType == 2 {
		// 删评论：comment_id 指针必须非 nil、非空且为合法正数
		if request.CommentId == nil || strings.TrimSpace(*request.CommentId) == "" {
			return &comment.CommentActionResponse{
				StatusCode: errcode.BadRequest,
				StatusMsg:  proto.String("comment_id 不能为空"),
			}, nil
		}
		commentId, parseErr := strconv.ParseInt(strings.TrimSpace(*request.CommentId), 10, 64)
		if parseErr != nil || commentId <= 0 {
			global.InfoLogger.Error(constant.CommentServiceName,
				zap.String("commentId", *request.CommentId),
				zap.Error(parseErr),
			)
			return &comment.CommentActionResponse{
				StatusCode: errcode.BadRequest,
				StatusMsg:  proto.String("comment_id 参数错误"),
			}, nil
		}
		resp, err = deleteComment(ctx, request.VideoId, commentId, user.Id)
	} else {
		global.InfoLogger.Error(constant.CommentServiceName,
			zap.Int64("actionType", actionType),
		)
		resp = &comment.CommentActionResponse{
			StatusCode: errcode.BadRequest,
			StatusMsg:  proto.String("不支持的操作类型"),
		}
	}
	return
}

// deleteComment 删除评论（软删除）。
// 参数：videoId 视频 id、commentId 评论 id、userId 当前操作者（必须是评论作者本人）。
//
// 流程：
//  1. 按 (video_id, comment_id) 查评论；查不到 → 业务错误
//  2. 权限校验：cmt.UserId != userId（不是自己的评论）→ 业务错误
//  3. dao 的 Delete() 执行软删除（GORM 因为 model.Comment 有 gorm.DeletedAt，会执行
//     UPDATE comments SET deleted_at = NOW() WHERE ...，而不是物理 DELETE）
//  4. redisutil.DelComment(videoId) 把 Redis 里该视频的评论数 -1 并置脏标记
//
// 注意：
//   - 软删除后 CommentList 的查询会自动过滤 deleted_at IS NOT NULL 的评论；
//   - 第 3 步 Delete 返回的 error 没有检查，直接被第 4 步赋值覆盖了；redisutil.DelComment 的 error 也只检查到最后一次赋值（err = ...）。
func deleteComment(ctx context.Context, videoId int64, commentId int64, userId int64) (resp *comment.CommentActionResponse, err error) {

	cmt := &model.Comment{}
	// dao 查询该评论（WithContext + Where + First 取一条）
	cmt, err = dao.Q.WithContext(ctx).Comment.
		Where(dao.Comment.VideoId.Eq(videoId), dao.Comment.CommentId.Eq(commentId)).
		First()
	if err != nil {
		global.InfoLogger.Error(constant.CommentServiceName,
			zap.Int64("videoId", videoId),
			zap.Int64("commentId", commentId),
			zap.Error(err),
		)

		code := int32(errcode.InternalError)
		msg := "查询评论失败，请稍后重试"
		if errors.Is(err, gorm.ErrRecordNotFound) {
			code = errcode.NotFound
			msg = "评论不存在或已被删除"
		}
		resp = &comment.CommentActionResponse{
			StatusCode: code,
			StatusMsg:  proto.String(msg),
		}
		err = nil
		return
	}
	// 权限判断：只有评论的作者本人可以删除自己的评论
	if cmt.UserId != userId {
		global.InfoLogger.Error(constant.CommentServiceName,
			zap.Int64("comment.UserId", cmt.UserId),
			zap.Int64("userId", userId),
			zap.Int64("videoId", videoId),
			zap.Int64("commentId", commentId),
			zap.Error(err),
		)
		resp = &comment.CommentActionResponse{
			StatusCode: errcode.Forbidden,
			StatusMsg:  proto.String("无权删除该评论"),
		}
		err = nil
		return
	}

	// 软删除：GORM 的 Delete 对含 gorm.DeletedAt 的模型只会 UPDATE deleted_at，不会真的删行
	result, delErr := dao.Q.WithContext(ctx).Comment.
		Where(dao.Comment.CommentId.Eq(commentId), dao.Comment.VideoId.Eq(videoId)).
		Delete()
	if delErr != nil {
		global.InfoLogger.Error(constant.CommentServiceName,
			zap.Int64("videoId", videoId), zap.Int64("commentId", commentId),
			zap.Error(delErr), zap.String("msg", "删除评论失败"))
		return &comment.CommentActionResponse{
			StatusCode: errcode.InternalError,
			StatusMsg:  proto.String("删除评论失败，请稍后重试"),
		}, nil
	}
	if result.RowsAffected == 0 {
		global.InfoLogger.Error(constant.CommentServiceName,
			zap.Int64("videoId", videoId), zap.Int64("commentId", commentId),
			zap.String("msg", "评论不存在或已被删除"))
		return &comment.CommentActionResponse{
			StatusCode: errcode.NotFound,
			StatusMsg:  proto.String("评论不存在或已被删除"),
		}, nil
	}

	// MySQL 删除成功后再扣 Redis 评论数；失败则恢复软删除并返回错误，让用户可重试
	if err := redisutil.DelComment(videoId); err != nil {
		global.InfoLogger.Error(constant.CommentServiceName,
			zap.Int64("videoId", videoId), zap.Int64("commentId", commentId),
			zap.String("msg", "评论已删除但更新 Redis 评论数失败，回滚软删除"), zap.Error(err))
		if re := global.DB.WithContext(ctx).Table("comments").
			Where("comment_id = ?", commentId).
			Update("deleted_at", nil).Error; re != nil {
			global.InfoLogger.Error(constant.CommentServiceName,
				zap.Int64("videoId", videoId), zap.Int64("commentId", commentId),
				zap.String("msg", "删除评论回滚失败：恢复 deleted_at 失败"), zap.Error(re))
		}
		return &comment.CommentActionResponse{
			StatusCode: errcode.InternalError,
			StatusMsg:  proto.String("删除评论失败，请稍后重试"),
		}, nil
	}

	resp = &comment.CommentActionResponse{
		StatusCode: errcode.Success,
		StatusMsg:  proto.String("ok"),
	}
	return
}

// formatCommentDate 把毫秒级 Unix 时间戳格式化为完整日期时间；<=0 返回空串。
func formatCommentDate(ms int64) string {
	if ms <= 0 {
		return ""
	}
	return time.UnixMilli(ms).Format("2006-01-02 15:04:05")
}

// addComment 新增一条评论。
// 参数：videoId 视频 id、user 评论者（pb.User）、commentText 评论内容。
//
// 流程：
//  1. 构造 model.Comment{VideoId, UserId, Content} 并 Create 到 comments 表
//  2. redisutil.AddComment(videoId) 把 Redis 里该视频的评论数 +1 并置脏标记
//  3. 返回包含新评论的响应（Id、User、Content、CreateDate=完整日期时间）
func addComment(ctx context.Context, videoId int64, user *pb.User, commentText string) (resp *comment.CommentActionResponse, err error) {
	cmt := &model.Comment{
		VideoId:    videoId,
		UserId:     user.Id,
		Content:    commentText,
		CreateDate: time.Now().UnixMilli(),
	}

	if err := dao.Q.WithContext(ctx).Comment.Create(cmt); err != nil {
		global.InfoLogger.Error(constant.CommentServiceName,
			zap.Int64("videoId", videoId),
			zap.Int64("userId", user.Id),
			zap.String("content", commentText),
			zap.Error(err),
		)
		return &comment.CommentActionResponse{
			StatusCode: errcode.InternalError,
			StatusMsg:  proto.String("发布评论失败，请稍后重试"),
		}, nil
	}

	// Redis 评论数 +1；失败则硬删除刚插入的评论并返回错误，避免"评论存在但计数永久少 1"
	if err := redisutil.AddComment(videoId); err != nil {
		global.InfoLogger.Error(constant.CommentServiceName,
			zap.Int64("videoId", videoId),
			zap.Int64("commentId", cmt.CommentId),
			zap.Error(err),
			zap.String("msg", "评论已落库但更新 Redis 评论数失败，回滚删除评论"),
		)
		if re := global.DB.WithContext(ctx).Unscoped().
			Where("comment_id = ?", cmt.CommentId).
			Delete(&model.Comment{}).Error; re != nil {
			global.InfoLogger.Error(constant.CommentServiceName,
				zap.Int64("videoId", videoId), zap.Int64("commentId", cmt.CommentId),
				zap.String("msg", "新增评论回滚失败：硬删除评论失败"), zap.Error(re))
		}
		return &comment.CommentActionResponse{
			StatusCode: errcode.InternalError,
			StatusMsg:  proto.String("发布评论失败，请稍后重试"),
		}, nil
	}

	resp = &comment.CommentActionResponse{
		StatusCode: errcode.Success,
		StatusMsg:  proto.String("ok"),
		Comment: &comment.Comment{
			Id:         cmt.CommentId,
			User:       user,
			Content:    cmt.Content,
			CreateDate: formatCommentDate(cmt.CreateDate),
		},
	}
	return
}

// getUids 从评论列表里提取不重复的评论者用户 id 列表。
//
// 写法上是“限流 goroutine 池 + sync.Map 去重”的模板：
// getUids 从评论列表里提取不重复的评论者用户 id 列表（顺序遍历 + map 去重，避免并发 append 数据竞争）。
func getUids(comments []*model.Comment) []int64 {
	seen := make(map[int64]struct{}, len(comments))
	ids := make([]int64, 0, len(comments))
	for _, cmt := range comments {
		if _, ok := seen[cmt.UserId]; !ok {
			seen[cmt.UserId] = struct{}{}
			ids = append(ids, cmt.UserId)
		}
	}
	return ids
}

// GetUsers 按 id 列表批量查询用户（SELECT * FROM user WHERE id IN (...))。
// 查询失败时返回 error；空列表直接返回空切片，不执行 SQL。
func GetUsers(ctx context.Context, ids []int64) ([]*model.User, error) {
	if len(ids) == 0 {
		return []*model.User{}, nil
	}
	var users []*model.User
	if err := global.DB.WithContext(ctx).Table("user").Where("id IN ?", ids).Find(&users).Error; err != nil {
		global.InfoLogger.Error(constant.CommentServiceName,
			zap.String("UserIds", fmt.Sprintf("%+v", ids)),
			zap.Error(err),
		)
		return nil, err
	}
	return users, nil
}

// 说明：原 addCommentErr 试图通过指针参数修改调用方 resp，但 Go 参数是按值传递的，
// 重新赋值只影响副本；现已删除，Create 失败直接在 addComment 中构造错误响应返回。
