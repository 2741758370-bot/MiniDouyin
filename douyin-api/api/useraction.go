package api

import (
	rpb "demotest/douyin-api/proto/relation"
	"net/http"
	"strconv"

	"github.com/gin-gonic/gin"
	"go.uber.org/zap"
)

/*
1. 用户关注操作接口 Post
接口：POST /douyin/relation/action/?token=...&to_user_id=...&action_type=1或2
action_type：1=关注，2=取消关注
*/
func UserRelationAction(ctx *gin.Context) {
	toUserID, err := strconv.ParseInt(ctx.Query("to_user_id"), 10, 64)
	if err != nil || toUserID <= 0 {
		ctx.JSON(http.StatusBadRequest, gin.H{
			"status_code": 400,
			"status_msg":  "to_user_id 参数错误",
		})
		return
	}
	actionType, err := strconv.ParseInt(ctx.Query("action_type"), 10, 32)
	if err != nil || (actionType != 1 && actionType != 2) {
		ctx.JSON(http.StatusBadRequest, gin.H{
			"status_code": 400,
			"status_msg":  "action_type 参数错误",
		})
		return
	}

	rpcCtx, cancel := rpcContext(ctx)
	defer cancel()
	resp, err := relationClient.UserRelationAction(rpcCtx, &rpb.UserRelationActionReq{
		Token:      ctx.Query("token"),
		ToUserId:   toUserID,
		ActionType: int32(actionType),
	})
	if err != nil {
		zap.S().Errorw("[api]调用【UserRelationAction】接口失败", "msg", err.Error())
		ctx.JSON(http.StatusInternalServerError, gin.H{
			"status_code": 500,
			"status_msg":  "Internal Server Error",
		})
		return
	}
	ctx.JSON(http.StatusOK, gin.H{
		"status_code": resp.StatusCode,
		"status_msg":  resp.StatusMsg,
	})
}

/*
2. 查询用户的关注列表接口 Get
接口：GET /douyin/relation/follow/list/?token=...&user_id=...
*/
func UserRelationFollowList(ctx *gin.Context) {
	userID, err := strconv.ParseInt(ctx.Query("user_id"), 10, 64)
	if err != nil || userID <= 0 {
		ctx.JSON(http.StatusBadRequest, gin.H{
			"status_code": 400,
			"status_msg":  "user_id 参数错误",
		})
		return
	}

	rpcCtx, cancel := rpcContext(ctx)
	defer cancel()
	resp, err := relationClient.UserRelationFollowList(rpcCtx, &rpb.UserRelationFollowListReq{
		Token:  ctx.Query("token"),
		UserId: userID,
	})
	if err != nil {
		zap.S().Errorw("[api]调用【UserRelationFollowList】接口失败", "msg", err.Error())
		ctx.JSON(http.StatusInternalServerError, gin.H{
			"status_code": 500,
			"status_msg":  "Internal Server Error",
		})
		return
	}
	ctx.JSON(http.StatusOK, gin.H{
		"status_code": resp.StatusCode,
		"status_msg":  resp.StatusMsg,
		"user_list":   resp.UserList,
	})
}

/*
3. 查询用户粉丝列表接口 Get
接口：GET /douyin/relation/follower/list/?token=...&user_id=...
*/
func UserRelationFollowerList(ctx *gin.Context) {
	userID, err := strconv.ParseInt(ctx.Query("user_id"), 10, 64)
	if err != nil || userID <= 0 {
		ctx.JSON(http.StatusBadRequest, gin.H{
			"status_code": 400,
			"status_msg":  "user_id 参数错误",
		})
		return
	}

	rpcCtx, cancel := rpcContext(ctx)
	defer cancel()
	resp, err := relationClient.UserRelationFollowerList(rpcCtx, &rpb.UserRelationFollowerListReq{
		Token:  ctx.Query("token"),
		UserId: userID,
	})
	if err != nil {
		zap.S().Errorw("[api]调用【UserRelationFollowerList】接口失败", "msg", err.Error())
		ctx.JSON(http.StatusInternalServerError, gin.H{
			"status_code": 500,
			"status_msg":  "Internal Server Error",
		})
		return
	}
	ctx.JSON(http.StatusOK, gin.H{
		"status_code": resp.StatusCode,
		"status_msg":  resp.StatusMsg,
		"user_list":   resp.UserList,
	})
}

/*
4. 查询用户好友列表接口 Get
接口：GET /douyin/relation/friend/list/?token=...&user_id=...
*/
func UserRelationFriendList(ctx *gin.Context) {
	userID, err := strconv.ParseInt(ctx.Query("user_id"), 10, 64)
	if err != nil || userID <= 0 {
		ctx.JSON(http.StatusBadRequest, gin.H{
			"status_code": 400,
			"status_msg":  "user_id 参数错误",
		})
		return
	}

	rpcCtx, cancel := rpcContext(ctx)
	defer cancel()
	resp, err := relationClient.UserRelationFriendList(rpcCtx, &rpb.UserRelationFriendListReq{
		Token:  ctx.Query("token"),
		UserId: userID,
	})
	if err != nil {
		zap.S().Errorw("[api]调用【UserRelationFriendList】接口失败", "msg", err.Error())
		ctx.JSON(http.StatusInternalServerError, gin.H{
			"status_code": 500,
			"status_msg":  "Internal Server Error",
		})
		return
	}
	ctx.JSON(http.StatusOK, gin.H{
		"status_code": resp.StatusCode,
		"status_msg":  resp.StatusMsg,
		"user_list":   resp.UserList,
	})
}
