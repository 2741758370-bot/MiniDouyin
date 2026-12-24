package api

import (
	mpb "demotest/douyin-api/proto/message"
	"demotest/douyin-api/util"
	"demotest/douyin-api/ws"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/gin-gonic/gin"
	"go.uber.org/zap"
)

/*
用户发送消息接口 Post
接口：POST /douyin/message/action/?token=...&to_user_id=...&action_type=...&content=...
路由上先挂了 AuthMiddleware（登录校验）和 MessageActionMiddleware（content 敏感词过滤）。
*/
func UserMessageAction(ctx *gin.Context) {
	toUserID, err := strconv.ParseInt(ctx.Query("to_user_id"), 10, 64)
	if err != nil || toUserID <= 0 {
		ctx.JSON(http.StatusBadRequest, gin.H{
			"status_code": 400,
			"status_msg":  "to_user_id 参数错误",
		})
		return
	}
	actionType, err := strconv.ParseInt(ctx.Query("action_type"), 10, 32)
	if err != nil || actionType <= 0 {
		ctx.JSON(http.StatusBadRequest, gin.H{
			"status_code": 400,
			"status_msg":  "action_type 参数错误",
		})
		return
	}
	content := ctx.Query("content")
	if actionType == 1 && strings.TrimSpace(content) == "" {
		ctx.JSON(http.StatusBadRequest, gin.H{
			"status_code": 400,
			"status_msg":  "消息内容不能为空",
		})
		return
	}

	rpcCtx, cancel := rpcContext(ctx)
	defer cancel()
	resp, err := messageClient.MessageAction(rpcCtx, &mpb.MessageActionReq{
		Token:      ctx.Query("token"),
		ToUserId:   toUserID,
		ActionType: int32(actionType),
		Content:    content,
	})
	if err != nil {
		zap.S().Errorw("[api]调用【UserMessageAction】接口失败", "msg", err.Error())
		ctx.JSON(http.StatusInternalServerError, gin.H{
			"status_code": 500,
			"status_msg":  "Internal Server Error",
		})
		return
	}
	// 发送成功后通过 WebSocket 通知在线的接收方立即拉取新消息
	if resp.StatusCode == 0 {
		if uid, ok := util.CurrentUID(ctx); ok {
			ws.DefaultHub.PushToUser(toUserID, ws.Event{
				Type:       "new_message",
				FromUserID: uid,
				ToUserID:   toUserID,
				CreatedAt:  time.Now().UnixMilli(),
			})
		}
	}
	ctx.JSON(http.StatusOK, gin.H{
		"status_code": resp.StatusCode,
		"status_msg":  resp.StatusMsg,
	})
}

/*
查询用户聊天记录
接口：GET /douyin/message/chat/?token=...&to_user_id=...&pre_msg_time=...
路由上挂了 AuthMiddleware。
*/
func UserMessageChat(ctx *gin.Context) {
	toUserID, err := strconv.ParseInt(ctx.Query("to_user_id"), 10, 64)
	if err != nil || toUserID <= 0 {
		ctx.JSON(http.StatusBadRequest, gin.H{
			"status_code": 400,
			"status_msg":  "to_user_id 参数错误",
		})
		return
	}
	var preMsgTime int64
	if s := ctx.Query("pre_msg_time"); s != "" && s != "0" {
		preMsgTime, err = strconv.ParseInt(s, 10, 64)
		if err != nil || preMsgTime < 0 {
			ctx.JSON(http.StatusBadRequest, gin.H{
				"status_code": 400,
				"status_msg":  "pre_msg_time 参数错误",
			})
			return
		}
	}

	rpcCtx, cancel := rpcContext(ctx)
	defer cancel()
	resp, err := messageClient.MessageChat(rpcCtx, &mpb.MessageChatReq{
		Token:      ctx.Query("token"),
		ToUserId:   toUserID,
		PreMsgTime: preMsgTime,
	})
	if err != nil {
		zap.S().Errorw("[api]调用【UserMessageChat】接口失败", "msg", err.Error())
		ctx.JSON(http.StatusInternalServerError, gin.H{
			"status_code": 500,
			"status_msg":  "Internal Server Error",
		})
		return
	}
	ctx.JSON(http.StatusOK, gin.H{
		"status_code":  resp.StatusCode,
		"status_msg":   resp.StatusMsg,
		"message_list": resp.MessageList,
	})
}
