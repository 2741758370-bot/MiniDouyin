// message.go 实现消息服务 MessageServer 的业务逻辑（gRPC 服务端实现）：
//   - MessageAction：发送一条私信（写入 MySQL message 表）
//   - MessageChat：查询与某个用户的聊天记录（首次全量 / 增量按 pre_msg_time）
//
// 依赖：global.DB（MySQL，GORM）、global.RS（Redis，token→userId 映射）。
// 表结构：message(msg_id 自增主键, content, to_user_id, user_id, create_time(毫秒), action_type)。
//
// 注意：本文件里没有使用任何 gorm-gen DAO，全是 global.DB 直接查询；
//
//	两个方法都有一些未做校验/方向遗漏的问题，见各函数注释（已记录在待修 bug 清单）。
package handler

import (
	"context"
	"demotest/common/errcode"
	apiutil "demotest/douyin-api/util"
	"demotest/social-service/global"
	mpb "demotest/social-service/proto/message"
	"log"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"
)

// maxMessageLength 单条私信最大字符数（按 rune 计）。
const maxMessageLength = 1000

// TODO 用来用户消息的handler
/*
	MessageChat(context.Context, *MessageChatReq) (*MessageChatResp, error)
	MessageAction(context.Context, *MessageActionReq) (*MessageActionResp, error)
*/

// MessageServer 是消息服务的实现类型（空结构体）。
// 嵌入 mpb.UnimplementedMessageServerServer 提供默认占位方法/满足接口的嵌入要求，
// 自己写的 MessageAction / MessageChat 会覆盖默认实现。
type MessageServer struct {
	mpb.UnimplementedMessageServerServer
}

/*
	1.用户发送消息的接口
*/

// Message 对应 MySQL 的 message 表（GORM 默认字段名转 snake_case 作为列名）：
//
//	MsgID      -> msg_id      主键，自增（gorm 标签 primaryKey;autoIncrement）
//	Content    -> content     消息文字内容
//	ToUserID   -> to_user_id  接收者用户 id
//	UserId     -> user_id     发送者用户 id（注意字段拼写是 UserId，不是 UserID，但 GORM 都能映射成 user_id）
//	CreateTime -> create_time 发送时间（毫秒级 Unix 时间戳，bigint）
//	ActionType -> action_type 消息动作类型
type Message struct {
	MsgID      int64 `gorm:"primaryKey;autoIncrement"`
	Content    string
	ToUserID   int64
	UserId     int64
	CreateTime int64
	ActionType int32
}

// MessageAction 发送私信的 gRPC 方法。
//
// 请求字段：Token（发送者登录 token）、ToUserId（接收者 id）、ActionType、Content（内容）。
// 流程：
//  1. token → Redis 查当前登录用户 id（Intuid）；查不到返回 StatusCode: 401 "请先登录"
//  2. 用当前时间生成毫秒级时间戳 timestamp := UnixNano() / 1e6
//  3. 构造 Message{Content, ToUserID, UserId: Intuid, CreateTime: timestamp, ActionType}，
//     用 global.DB.Table("message").Omit("msg_id").Create(&message) 插入（Omit("msg_id") 让自增主键由数据库生成）
//  4. 插入失败返回 500 "database error"；成功返回 0 "success"
//
// 注意：不检查 content 是否为空、to_user_id 是否合法/存在，也不禁止给自己发消息；
//
//	返回值 = resp, nil（业务失败也放在 StatusCode 里）。
func (s *MessageServer) MessageAction(ctx context.Context, req *mpb.MessageActionReq) (*mpb.MessageActionResp, error) {
	fail := func(code int32, msg string) (*mpb.MessageActionResp, error) {
		return &mpb.MessageActionResp{StatusCode: code, StatusMsg: msg}, nil
	}

	// 1. token → 当前登录用户 id（复用 resolveLoginUID，区分未登录与 Redis 故障）
	Intuid, code, msg := resolveLoginUID(req.Token)
	if code != 0 {
		return fail(code, msg)
	}

	// 2. 动作类型：目前只支持 1=发送消息
	if req.ActionType != 1 {
		return fail(errcode.BadRequest, "不支持的消息动作类型")
	}

	// 3. 接收者校验：必须为正数、不能是自己、必须存在
	if req.ToUserId <= 0 {
		return fail(errcode.BadRequest, "to_user_id 参数错误")
	}
	if req.ToUserId == Intuid {
		return fail(errcode.BadRequest, "不能给自己发消息")
	}
	exists, err := targetUserExists(ctx, req.ToUserId)
	if err != nil {
		log.Printf("查询目标用户失败: %v", err)
		return fail(errcode.InternalError, "查询用户失败，请稍后重试")
	}
	if !exists {
		return fail(errcode.NotFound, "用户不存在")
	}

	// 4. 内容校验：非空、长度上限、敏感词
	content := strings.TrimSpace(req.Content)
	if content == "" {
		return fail(errcode.BadRequest, "消息内容不能为空")
	}
	if utf8.RuneCountInString(content) > maxMessageLength {
		return fail(errcode.BadRequest, "消息内容过长")
	}
	if apiutil.WorldFilter == nil {
		log.Printf("敏感词过滤器未初始化")
		return fail(errcode.InternalError, "敏感词过滤器不可用")
	}
	if res := apiutil.WorldFilter.FindWordsNoUserId(content); len(res.Words) != 0 {
		log.Printf("消息内容含敏感词 userId=%d words=%v", Intuid, res.Words)
		return fail(errcode.BadRequest, "内容含有敏感信息！")
	}

	// 5. 插入 message 表（毫秒时间戳）
	timestamp := time.Now().UnixNano() / int64(1e6)
	message := Message{
		Content:    content,
		ToUserID:   req.ToUserId,
		UserId:     Intuid,
		CreateTime: timestamp,
		ActionType: req.ActionType,
	}
	result := global.DB.WithContext(ctx).Table("message").Omit("msg_id").Create(&message)
	if result.Error != nil {
		log.Printf("插入消息失败: %v", result.Error)
		return fail(errcode.InternalError, "发送消息失败，请稍后重试")
	}
	return fail(errcode.Success, "success")
}

/*
	2.查看用户聊天记录的接口

*/

/*
	TODO 发送消息的第一次记录没有传递时间,如果时间传来==0那就说明是第一次请求
	如果不等于0，因为前端可能是push数组的，所以需要追加而不是全部查询出来，追加的数组就是新发送的消息，所以需要查询出来比PreMsgTime还要大的时间

	前端的请求就是一直查一直查，所以后端要处理请求的限制
*/

// MessageChat 查询聊天记录的 gRPC 方法。
//
// 请求字段：Token（当前用户 token）、ToUserId（聊天对象 id）、PreMsgTime（上次拿到的最新消息时间，毫秒）。
// 返回：MessageChatResp{StatusCode, StatusMsg, MessageList []*mpb.Message}。
//
// 流程（按 PreMsgTime 分两种）：
//
//	① PreMsgTime == 0（首次查询/全量）：
//	     - 检查登录（Intuid==0 → 403 请先登录）
//	     - 查双方所有消息：WHERE (user_id=ToUserId AND to_user_id=Intuid) OR (user_id=Intuid AND to_user_id=ToUserId)
//	       （即"对方发给我的 + 我发给对方的"）
//	     - 每条转成 mpb.Message{Id: MsgID, ToUserId, FromUserId: UserId, Content, CreateTime: 字符串}
//	     - 返回 0 success + message_list
//	② PreMsgTime != 0（增量查询）：
//	     - 查新消息：WHERE user_id=req.ToUserId AND to_user_id=Intuid AND create_time > PreMsgTime ORDER BY create_time ASC
//	     - 同样转换并返回
//
// 注意（已记录的 bug/隐患）：
//   - 首次查询没有 ORDER BY（顺序不保证）、没有分页（聊天记录多了全量返回）；
//   - 增量查询只查了"对方→我"这一个方向（user_id=ToUserId AND to_user_id=Intuid），漏掉我这段时间发给对方的消息；
//   - 增量分支没有检查 Intuid == 0（未登录时 Intuid=0 也会执行查询）；
//   - 增量查询忽略错误（`_ = ...Error`）；CreateTime 是 int64 毫秒，这里转成字符串返回。
func (s *MessageServer) MessageChat(ctx context.Context, req *mpb.MessageChatReq) (*mpb.MessageChatResp, error) {
	// token → 当前登录用户 id（首次查询和增量查询都必须先登录）
	Intuid, code, msg := resolveLoginUID(req.Token)
	if code != 0 {
		return &mpb.MessageChatResp{StatusCode: code, StatusMsg: msg}, nil
	}
	if req.ToUserId <= 0 {
		return &mpb.MessageChatResp{StatusCode: errcode.BadRequest, StatusMsg: "to_user_id 参数错误"}, nil
	}
	if req.PreMsgTime < 0 {
		return &mpb.MessageChatResp{StatusCode: errcode.BadRequest, StatusMsg: "pre_msg_time 参数错误"}, nil
	}

	var messages []Message
	if req.PreMsgTime == 0 {
		// 首次查询：双方之间的全部历史消息，按时间正序（旧→新）
		if err := global.DB.WithContext(ctx).Table("message").
			Where("(user_id = ? AND to_user_id = ?) OR (user_id = ? AND to_user_id = ?)",
				req.ToUserId, Intuid, Intuid, req.ToUserId).
			Order("create_time ASC, msg_id ASC").
			Find(&messages).Error; err != nil {
			log.Printf("查询聊天记录失败: %v", err)
			return &mpb.MessageChatResp{StatusCode: errcode.InternalError, StatusMsg: "查询聊天记录失败，请稍后重试"}, nil
		}
	} else {
		// 增量查询：双方比 PreMsgTime 更新的消息（两个方向都要查）
		if err := global.DB.WithContext(ctx).Table("message").
			Where("((user_id = ? AND to_user_id = ?) OR (user_id = ? AND to_user_id = ?)) AND create_time > ?",
				req.ToUserId, Intuid, Intuid, req.ToUserId, req.PreMsgTime).
			Order("create_time ASC, msg_id ASC").
			Find(&messages).Error; err != nil {
			log.Printf("增量查询聊天记录失败: %v", err)
			return &mpb.MessageChatResp{StatusCode: errcode.InternalError, StatusMsg: "查询聊天记录失败，请稍后重试"}, nil
		}
	}

	messageList := make([]*mpb.Message, 0, len(messages))
	for _, m := range messages {
		messageList = append(messageList, &mpb.Message{
			Id:         m.MsgID,
			ToUserId:   m.ToUserID,
			FromUserId: m.UserId,
			Content:    m.Content,
			CreateTime: strconv.FormatInt(m.CreateTime, 10),
		})
	}
	return &mpb.MessageChatResp{
		StatusCode:  errcode.Success,
		StatusMsg:   "success",
		MessageList: messageList,
	}, nil
}
