// relation.go 实现社交关系服务（关注/取关、关注列表、粉丝列表、好友列表）的 gRPC 业务逻辑。
//
// proto 文件是 relation.proto：虽然它定义的服务名在生成代码里叫 UserService（所以注册时用
// vpb.RegisterUserServiceServer），但实际职责是“用户关注关系”。
//
// 表结构：attention（关注关系表，逻辑上 (user_id, to_user_id) 一行表示 user_id 关注了 to_user_id）：
//
//	关注 A→B 后：A 的 followCount（关注数）+1，B 的 followerCount（粉丝数）+1（在 Redis 里加减，定时回写 MySQL）
//	A 与 B 是好友（互关）：attention 里同时存在 (A,B) 和 (B,A) 两条记录
//
// 依赖：global.DB（MySQL，GORM）、global.RS（Redis）、util.*（Redis 计数工具）。
// 注意：本文件用到了 redis 计数工具里的 FollowCount/FollowerCount 增减函数。
package handler

import (
	"context"
	"demotest/common/errcode"
	util "demotest/common/redisutil"
	"demotest/social-service/global"
	"errors"
	"fmt"
	"log"
	"strconv"
	"strings"

	"demotest/social-service/proto/relation"
	"github.com/go-redis/redis"
	gomysql "github.com/go-sql-driver/mysql"
)

// resolveLoginUID 解析登录 token：
//   - 成功返回 (uid, 0, "")
//   - 未登录/token 无效返回 (0, 401, "请先登录")
//   - Redis 故障返回 (0, 500, "服务暂时不可用")
func resolveLoginUID(token string) (int64, int32, string) {
	if token == "" {
		return 0, errcode.Unauthorized, "请先登录"
	}
	uidStr, err := global.RS.Get(token).Result()
	if err != nil {
		if err == redis.Nil {
			return 0, errcode.Unauthorized, "请先登录"
		}
		log.Printf("读取登录 token 失败: %v", err)
		return 0, errcode.InternalError, "服务暂时不可用"
	}
	uid, parseErr := strconv.ParseInt(uidStr, 10, 64)
	if parseErr != nil || uid <= 0 {
		return 0, errcode.Unauthorized, "请先登录"
	}
	return uid, 0, ""
}

// targetUserExists 检查目标用户是否存在（按主键 COUNT）。
func targetUserExists(ctx context.Context, userID int64) (bool, error) {
	var count int64
	if err := global.DB.WithContext(ctx).Table("user").Where("id = ?", userID).Count(&count).Error; err != nil {
		return false, err
	}
	return count > 0, nil
}

// friendLatestMessage 承接"每个好友最新一条消息"的批量查询结果。
type friendLatestMessage struct {
	FriendID int64  `gorm:"column:friend_id"`
	Content  string `gorm:"column:content"`
	UserId   int64  `gorm:"column:user_id"`
}

// isDuplicateKeyErr 判断是否 MySQL 唯一键冲突错误（1062 Duplicate entry）。
func isDuplicateKeyErr(err error) bool {
	var mysqlErr *gomysql.MySQLError
	return errors.As(err, &mysqlErr) && mysqlErr.Number == 1062
}

// TODO 用来做用户关系的接口

// RelationServer 是关系服务的实现类型（空结构体 + 嵌入默认实现）。
// 语法点：嵌入 rpb.UnimplementedUserServiceServer（rpb 是 proto/relation 生成包的包名），
// 它提供默认占位方法并满足生成接口的嵌入要求；下面自己写的四个方法覆盖默认实现。
type RelationServer struct {
	rpb.UnimplementedUserServiceServer
}

/*
	1.用户关注操作接口 Post
*/

// Attention 对应 MySQL 的 attention 表（关注关系）。
// 字段映射（GORM 默认命名）：UserID -> user_id（关注者）、ToUserID -> to_user_id（被关注者）。
// 一行 (user_id, to_user_id) 表示 user_id 关注了 to_user_id。
type Attention struct {
	UserID   int64
	ToUserID int64
	// 其他列...
}

// User 是本文件里临时定义的查询载体，对应 MySQL 的 user 表（不含 Password），
// 用于承接 `SELECT user.* ... JOIN attention` 的结果。
type User struct {
	ID              int64
	Name            string
	FollowCount     int64
	FollowerCount   int64
	IsFollow        bool
	Avatar          string
	BackgroundImage string
	Signature       string
	TotalFavorited  int64
	WorkCount       int64
	FavoriteCount   int64
}

// UserRelationAction 关注 / 取消关注（gRPC 方法，对应 HTTP POST /douyin/relation/action/）。
func (s *RelationServer) UserRelationAction(ctx context.Context, req *rpb.UserRelationActionReq) (*rpb.UserRelationActionResp, error) {
	fail := func(code int32, msg string) (*rpb.UserRelationActionResp, error) {
		return &rpb.UserRelationActionResp{StatusCode: code, StatusMsg: msg}, nil
	}

	// 1. token → 当前登录用户 id
	Intuid, code, msg := resolveLoginUID(req.Token)
	if code != 0 {
		return fail(code, msg)
	}
	// 2. 参数校验
	if req.ToUserId <= 0 {
		return fail(errcode.BadRequest, "to_user_id 参数错误")
	}
	if req.ToUserId == Intuid {
		return fail(errcode.BadRequest, "不能对自己操作")
	}
	if req.ActionType != 1 && req.ActionType != 2 {
		return fail(errcode.BadRequest, "action_type 参数错误")
	}

	// 3. 目标用户必须存在
	var targetCount int64
	if err := global.DB.WithContext(ctx).Table("user").
		Where("id = ?", req.ToUserId).Count(&targetCount).Error; err != nil {
		log.Printf("查询目标用户失败: %v", err)
		return fail(errcode.InternalError, "查询用户失败")
	}
	if targetCount == 0 {
		return fail(errcode.NotFound, "用户不存在")
	}

	if req.ActionType == 1 {
		// 4. 关注：直接插入 attention 行，由唯一索引 uk_attention_pair 保证不重复；
		// 重复关注（含并发）会返回 MySQL 1062，转成"已经关注过了"
		attention := Attention{UserID: Intuid, ToUserID: req.ToUserId}
		if err := global.DB.WithContext(ctx).Table("attention").Create(&attention).Error; err != nil {
			if isDuplicateKeyErr(err) {
				return fail(errcode.BadRequest, "已经关注过了")
			}
			log.Printf("插入关注关系失败: %v", err)
			return fail(errcode.InternalError, "关注失败，请稍后重试")
		}
		// 更新 Redis 计数：关注者 followCount +1，被关注者 followerCount +1；
		// 任一步失败都回滚已做的 Redis 计数并删除刚插入的 attention 行，返回失败让用户可重试
		rollbackAttention := func() {
			if derr := global.DB.WithContext(ctx).Table("attention").
				Where("user_id = ? AND to_user_id = ?", Intuid, req.ToUserId).
				Delete(&Attention{}).Error; derr != nil {
				log.Printf("关注回滚失败：删除 attention 失败 uid=%d to=%d: %v", Intuid, req.ToUserId, derr)
			}
		}
		if err := util.IncreaseFollowCount(Intuid); err != nil {
			log.Printf("更新关注数失败，回滚关注 uid=%d: %v", Intuid, err)
			rollbackAttention()
			return fail(errcode.InternalError, "关注失败，请稍后重试")
		}
		if err := util.IncreaseFollowerCount(req.ToUserId); err != nil {
			log.Printf("更新粉丝数失败，回滚关注 uid=%d to=%d: %v", Intuid, req.ToUserId, err)
			if re := util.DecreaseFollowCount(Intuid); re != nil {
				log.Printf("关注回滚失败：恢复关注数失败 uid=%d: %v", Intuid, re)
			}
			rollbackAttention()
			return fail(errcode.InternalError, "关注失败，请稍后重试")
		}
		return fail(errcode.Success, "success")
	}

	// 5. 取消关注：删除关系行
	result := global.DB.WithContext(ctx).Table("attention").
		Where("user_id = ? AND to_user_id = ?", Intuid, req.ToUserId).
		Delete(&Attention{})
	if result.Error != nil {
		log.Printf("删除关注关系失败: %v", result.Error)
		return fail(errcode.InternalError, "取消关注失败，请稍后重试")
	}
	if result.RowsAffected == 0 {
		return fail(errcode.BadRequest, "未关注该用户")
	}
	// 更新 Redis 计数：任一步失败都恢复 attention 行并回滚已减的计数，返回失败让用户可重试
	restoreAttention := func() {
		att := Attention{UserID: Intuid, ToUserID: req.ToUserId}
		if cerr := global.DB.WithContext(ctx).Table("attention").Create(&att).Error; cerr != nil {
			log.Printf("取消关注回滚失败：恢复 attention 失败 uid=%d to=%d: %v", Intuid, req.ToUserId, cerr)
		}
	}
	if err := util.DecreaseFollowCount(Intuid); err != nil {
		log.Printf("取消关注：更新关注数失败，回滚取消关注 uid=%d: %v", Intuid, err)
		restoreAttention()
		return fail(errcode.InternalError, "取消关注失败，请稍后重试")
	}
	if err := util.DecreaseFollowerCount(req.ToUserId); err != nil {
		log.Printf("取消关注：更新粉丝数失败，回滚取消关注 uid=%d to=%d: %v", Intuid, req.ToUserId, err)
		if re := util.IncreaseFollowCount(Intuid); re != nil {
			log.Printf("取消关注回滚失败：恢复关注数失败 uid=%d: %v", Intuid, re)
		}
		restoreAttention()
		return fail(errcode.InternalError, "取消关注失败，请稍后重试")
	}
	return fail(errcode.Success, "success")
}

/*
	2.查询用户的关注列表接口  Get
*/

// UserRelationFollowList 查询某个用户的关注列表（他关注了哪些人）。
//
// 请求字段：Token（必须已登录，仅用于校验 Intuid != 0）、UserId（要查谁，通常是目标用户 id）。
// 返回：UserRelationFollowListResp{StatusCode, StatusMsg, UserList []*rpb.User}。
//
// 流程：
//  1. token→Intuid；若 0 返回 500 "请先登录"
//  2. 一条 JOIN 查询：
//     SELECT user.* FROM user JOIN attention ON user.id = attention.to_user_id
//     WHERE attention.user_id = req.UserId
//     即 attention 里 user_id = 目标用户 的那些 to_user_id 对应的用户
//  3. 对每个用户：
//     - util.GetUserAllUserData(v.ID) 从 Redis 取 4 项计数（error 丢弃）
//     - 填 rpb.User：Id/Name/Avatar/BackgroundImage/Signature/WorkCount 来自 MySQL；FollowCount/FollowerCount/TotalFavorited/FavoriteCount 来自 Redis
//     - IsFollow 写死 true（TODO：应判断当前登录用户 Intuid 是否关注了 v.ID）
//  4. 返回 0 "success" + user_list
//
// 注意：关注列表里的 IsFollow 全是 true（其实不一定，只有"我"也关注他才是互关）；不校验 req.UserId 与 Intuid 关系。
func (s *RelationServer) UserRelationFollowList(ctx context.Context, req *rpb.UserRelationFollowListReq) (*rpb.UserRelationFollowListResp, error) {
	Intuid, code, msg := resolveLoginUID(req.Token)
	if code != 0 {
		return &rpb.UserRelationFollowListResp{
			StatusCode: code,
			StatusMsg:  msg,
		}, nil
	}
	if req.UserId <= 0 {
		return &rpb.UserRelationFollowListResp{
			StatusCode: errcode.BadRequest,
			StatusMsg:  "user_id 参数错误",
		}, nil
	}
	exists, err := targetUserExists(ctx, req.UserId)
	if err != nil {
		log.Printf("查询目标用户失败: %v", err)
		return &rpb.UserRelationFollowListResp{
			StatusCode: errcode.InternalError,
			StatusMsg:  "查询用户失败，请稍后重试",
		}, nil
	}
	if !exists {
		return &rpb.UserRelationFollowListResp{
			StatusCode: errcode.NotFound,
			StatusMsg:  "用户不存在",
		}, nil
	}

	// 关注列表 = attention 里 user_id = req.UserId 的记录对应的 to_user_id 用户
	// 有唯一索引 uk_attention_pair(user_id, to_user_id) 保证同一对关系只有一行，无需 DISTINCT
	var users []User
	if err := global.DB.WithContext(ctx).
		Select("user.*").Table("user").
		Joins("JOIN attention ON user.id = attention.to_user_id").
		Where("attention.user_id = ?", req.UserId).
		Find(&users).Error; err != nil {
		log.Printf("查询关注列表失败: %v", err)
		return &rpb.UserRelationFollowListResp{
			StatusCode: errcode.InternalError,
			StatusMsg:  "查询关注列表失败，请稍后重试",
		}, nil
	}

	userIDs := make([]int64, 0, len(users))
	for _, v := range users {
		userIDs = append(userIDs, v.ID)
	}

	// 查询当前登录用户 Intuid 是否关注了列表中的这些人（一次 IN 查询）
	followedSet := make(map[int64]bool)
	if len(userIDs) > 0 {
		var followedIDs []int64
		if err := global.DB.WithContext(ctx).Table("attention").
			Where("user_id = ? AND to_user_id IN ?", Intuid, userIDs).
			Pluck("to_user_id", &followedIDs).Error; err != nil {
			log.Printf("查询关注关系失败: %v", err)
			return &rpb.UserRelationFollowListResp{
				StatusCode: errcode.InternalError,
				StatusMsg:  "查询关注列表失败，请稍后重试",
			}, nil
		}
		for _, id := range followedIDs {
			followedSet[id] = true
		}
	}

	countsMap := util.GetUsersAllUserData(userIDs)

	userList := make([]*rpb.User, 0, len(users))
	for _, v := range users {
		counts := countsMap[v.ID]
		user := &rpb.User{
			Id:              v.ID,
			Name:            v.Name,
			FollowCount:     counts.FollowCount,
			FollowerCount:   counts.FollowerCount,
			IsFollow:        followedSet[v.ID],
			Avatar:          v.Avatar,
			BackgroundImage: v.BackgroundImage,
			Signature:       v.Signature,
			TotalFavorited:  counts.TotalFavorited,
			WorkCount:       v.WorkCount,
			FavoriteCount:   counts.FavoriteCount,
		}
		userList = append(userList, user)
	}

	return &rpb.UserRelationFollowListResp{
		StatusCode: errcode.Success,
		StatusMsg:  "success",
		UserList:   userList,
	}, nil
}

/*
	3.查询用户粉丝列表接口 Get
*/

// UserRelationFollowerList 查询某个用户的粉丝列表（谁关注了他）。
//
// 请求字段：Token（必须登录）、UserId（要查谁）。
// 返回：UserRelationFollowerListResp{StatusCode, StatusMsg, UserList []*rpb.User}。
//
// 流程：
//  1. token→Intuid；0 → 500 "请先登录"
//  2. JOIN 查询：
//     SELECT user.* FROM user JOIN attention ON user.id = attention.user_id AND attention.to_user_id = req.UserId
//     即 attention 里 to_user_id = 目标用户 的那些 user_id 对应的用户（粉丝）
//  3. 对每个粉丝：
//     - 查 attention 判断当前登录用户 Intuid 是否关注了这个粉丝 v.ID：有记录 → Isfollow=true
//     - util.GetUserAllUserData(v.ID) 取 Redis 计数
//     - 组装 rpb.User（IsFollow = Isfollow，其余同 FollowList）
//  4. 返回 0 "success" + user_list
//
// 注意：查询用户列表的 Find 错误没有检查；每个粉丝一次 attention 查询 + 一次 Redis 查询（N+1）。
func (s *RelationServer) UserRelationFollowerList(ctx context.Context, req *rpb.UserRelationFollowerListReq) (*rpb.UserRelationFollowerListResp, error) {
	Intuid, code, msg := resolveLoginUID(req.Token)
	if code != 0 {
		return &rpb.UserRelationFollowerListResp{
			StatusCode: code,
			StatusMsg:  msg,
		}, nil
	}
	if req.UserId <= 0 {
		return &rpb.UserRelationFollowerListResp{
			StatusCode: errcode.BadRequest,
			StatusMsg:  "user_id 参数错误",
		}, nil
	}
	exists, err := targetUserExists(ctx, req.UserId)
	if err != nil {
		log.Printf("查询目标用户失败: %v", err)
		return &rpb.UserRelationFollowerListResp{
			StatusCode: errcode.InternalError,
			StatusMsg:  "查询用户失败，请稍后重试",
		}, nil
	}
	if !exists {
		return &rpb.UserRelationFollowerListResp{
			StatusCode: errcode.NotFound,
			StatusMsg:  "用户不存在",
		}, nil
	}

	// 粉丝列表 = attention 里 to_user_id = req.UserId 的记录对应的 user_id 用户
	var users []User
	if err := global.DB.WithContext(ctx).
		Select("user.*").
		Table("user").
		Joins("JOIN attention ON user.id = attention.user_id AND attention.to_user_id = ?", req.UserId).
		Find(&users).Error; err != nil {
		log.Printf("查询粉丝列表失败: %v", err)
		return &rpb.UserRelationFollowerListResp{
			StatusCode: errcode.InternalError,
			StatusMsg:  "查询粉丝列表失败，请稍后重试",
		}, nil
	}

	userIDs := make([]int64, 0, len(users))
	for _, v := range users {
		userIDs = append(userIDs, v.ID)
	}

	// 一次批量查询：当前登录用户 Intuid 是否回关了这些粉丝
	followedSet := make(map[int64]bool)
	if len(userIDs) > 0 {
		var followedIDs []int64
		if err := global.DB.WithContext(ctx).Table("attention").
			Where("user_id = ? AND to_user_id IN ?", Intuid, userIDs).
			Pluck("to_user_id", &followedIDs).Error; err != nil {
			log.Printf("批量查询关注关系失败: %v", err)
			return &rpb.UserRelationFollowerListResp{
				StatusCode: errcode.InternalError,
				StatusMsg:  "查询粉丝列表失败，请稍后重试",
			}, nil
		}
		for _, id := range followedIDs {
			followedSet[id] = true
		}
	}

	countsMap := util.GetUsersAllUserData(userIDs)

	userList := make([]*rpb.User, 0, len(users))
	for _, v := range users {
		counts := countsMap[v.ID]
		userList = append(userList, &rpb.User{
			Id:              v.ID,
			Name:            v.Name,
			FollowCount:     counts.FollowCount,
			FollowerCount:   counts.FollowerCount,
			IsFollow:        followedSet[v.ID],
			Avatar:          v.Avatar,
			BackgroundImage: v.BackgroundImage,
			Signature:       v.Signature,
			TotalFavorited:  counts.TotalFavorited,
			WorkCount:       v.WorkCount,
			FavoriteCount:   counts.FavoriteCount,
		})
	}

	return &rpb.UserRelationFollowerListResp{
		StatusCode: errcode.Success,
		StatusMsg:  "success",
		UserList:   userList,
	}, nil
}

/*
	4.查询用户好友列表接口  Get
*/

// UserRelationFriendList 查询某个用户的好友列表（好友 = 互相关注的人）。
//
// 请求字段：Token（必须登录）、UserId（要查谁）。
// 返回：UserRelationFriendListResp{StatusCode, StatusMsg, UserList []*rpb.FriendUser}。
//
// 流程：
//  1. token→Intuid；0 → 500 "请先登录"
//  2. 用两个 attention 别名做自连接，找"既关注了目标用户、又被目标用户关注"的人（互关）：
//     SELECT user.* FROM user
//     JOIN attention AS a1 ON user.id = a1.user_id AND a1.to_user_id = ?   -- 候选人关注了目标用户
//     JOIN attention AS a2 ON user.id = a2.to_user_id AND a2.user_id = ?    -- 目标用户也关注了候选人
//     两个参数都是 req.UserId
//  3. 对每个好友 v：
//     - 查我与他的最新一条私信（message WHERE user_id=Intuid AND to_user_id=v.ID ORDER BY create_time DESC LIMIT 1），
//     取 Content 和 ActionType 填入 FriendUser.Message / MsgType
//     - util.GetUserAllUserData(v.ID) 取 4 项 Redis 计数
//     - 组装 rpb.FriendUser{Id,Name,FollowCount,FollowerCount,IsFollow:true(写死),Avatar,...,
//     Message: message.Content, MsgType: int64(message.ActionType)}
//  4. 返回 0 "success" + user_list
//
// 注意：
//   - FriendUser 里 IsFollow 写死 true（好友必然互关，但仍是 TODO 注释）；
//   - 最新消息查询只查了 user_id=Intuid AND to_user_id=v.ID 这一个方向（即"我发给他的"），
//     如果最新消息是对方发给我的，这里查不到；
//   - 错误处理缺失、N+1 查询（每个好友一次 message 查询 + Redis 查询）。
func (s *RelationServer) UserRelationFriendList(ctx context.Context, req *rpb.UserRelationFriendListReq) (*rpb.UserRelationFriendListResp, error) {
	Intuid, code, msg := resolveLoginUID(req.Token)
	if code != 0 {
		return &rpb.UserRelationFriendListResp{
			StatusCode: code,
			StatusMsg:  msg,
		}, nil
	}
	if req.UserId <= 0 {
		return &rpb.UserRelationFriendListResp{
			StatusCode: errcode.BadRequest,
			StatusMsg:  "user_id 参数错误",
		}, nil
	}
	exists, err := targetUserExists(ctx, req.UserId)
	if err != nil {
		log.Printf("查询目标用户失败: %v", err)
		return &rpb.UserRelationFriendListResp{
			StatusCode: errcode.InternalError,
			StatusMsg:  "查询用户失败，请稍后重试",
		}, nil
	}
	if !exists {
		return &rpb.UserRelationFriendListResp{
			StatusCode: errcode.NotFound,
			StatusMsg:  "用户不存在",
		}, nil
	}

	var friends []User
	// 互关查询：a1 表示"候选人→目标用户"的记录，a2 表示"目标用户→候选人"的记录；两条都存在才算好友。
	// attention 唯一索引保证每对关系一行，两次 JOIN 不会产生重复行。
	if err := global.DB.WithContext(ctx).Table("user").
		Select("user.*").
		Joins("JOIN attention AS a1 ON user.id = a1.user_id AND a1.to_user_id = ? "+
			"JOIN attention AS a2 ON user.id = a2.to_user_id AND a2.user_id = ?", req.UserId, req.UserId).
		Find(&friends).Error; err != nil {
		log.Printf("查询好友列表失败: %v", err)
		return &rpb.UserRelationFriendListResp{
			StatusCode: errcode.InternalError,
			StatusMsg:  "查询好友列表失败，请稍后重试",
		}, nil
	}
	friendIDs := make([]int64, 0, len(friends))
	for _, v := range friends {
		friendIDs = append(friendIDs, v.ID)
	}

	// 批量查询当前登录用户 Intuid 是否关注了这些好友
	followedSet := make(map[int64]bool)
	if len(friendIDs) > 0 {
		var followedIDs []int64
		if err := global.DB.WithContext(ctx).Table("attention").
			Where("user_id = ? AND to_user_id IN ?", Intuid, friendIDs).
			Pluck("to_user_id", &followedIDs).Error; err != nil {
			log.Printf("批量查询关注关系失败: %v", err)
			return &rpb.UserRelationFriendListResp{
				StatusCode: errcode.InternalError,
				StatusMsg:  "查询好友列表失败，请稍后重试",
			}, nil
		}
		for _, id := range followedIDs {
			followedSet[id] = true
		}
	}

	// 批量查询每个好友的最新一条消息（双向），MySQL 8 窗口函数按好友分区取最新一条
	latestMsgMap := make(map[int64]friendLatestMessage)
	if len(friendIDs) > 0 {
		placeholders := strings.TrimSuffix(strings.Repeat("?,", len(friendIDs)), ",")
		sql := fmt.Sprintf(`
			SELECT t.friend_id, t.content, t.user_id FROM (
				SELECT m.content, m.user_id, m.create_time, m.msg_id,
					CASE WHEN m.user_id = ? THEN m.to_user_id ELSE m.user_id END AS friend_id,
					ROW_NUMBER() OVER (
						PARTITION BY CASE WHEN m.user_id = ? THEN m.to_user_id ELSE m.user_id END
						ORDER BY m.create_time DESC, m.msg_id DESC
					) AS rn
				FROM message m
				WHERE (m.user_id = ? AND m.to_user_id IN (%s))
				   OR (m.user_id IN (%s) AND m.to_user_id = ?)
			) t WHERE t.rn = 1`, placeholders, placeholders)
		args := make([]interface{}, 0, 4+2*len(friendIDs))
		args = append(args, Intuid, Intuid, Intuid)
		for _, id := range friendIDs {
			args = append(args, id)
		}
		for _, id := range friendIDs {
			args = append(args, id)
		}
		args = append(args, Intuid)
		var latestList []friendLatestMessage
		if err := global.DB.WithContext(ctx).Raw(sql, args...).Scan(&latestList).Error; err != nil {
			log.Printf("批量查询好友最新消息失败: %v", err)
		} else {
			for _, m := range latestList {
				latestMsgMap[m.FriendID] = m
			}
		}
	}

	countsMap := util.GetUsersAllUserData(friendIDs)

	userList := make([]*rpb.FriendUser, 0, len(friends))
	for _, v := range friends {
		counts := countsMap[v.ID]
		msg := latestMsgMap[v.ID]
		var msgType int64
		if msg.Content != "" || msg.FriendID != 0 { // 查到了消息
			if msg.UserId == Intuid {
				msgType = 1 // 当前请求用户发送的消息
			} else {
				msgType = 0 // 当前请求用户接收的消息
			}
		}
		userList = append(userList, &rpb.FriendUser{
			Id:              v.ID,
			Name:            v.Name,
			FollowCount:     counts.FollowCount,
			FollowerCount:   counts.FollowerCount,
			IsFollow:        followedSet[v.ID],
			Avatar:          v.Avatar,
			BackgroundImage: v.BackgroundImage,
			Signature:       v.Signature,
			TotalFavorited:  counts.TotalFavorited,
			WorkCount:       v.WorkCount,
			FavoriteCount:   counts.FavoriteCount,
			Message:         msg.Content,
			MsgType:         msgType,
		})
	}
	return &rpb.UserRelationFriendListResp{
		StatusCode: errcode.Success,
		StatusMsg:  "success",
		UserList:   userList,
	}, nil
}
