package api

import (
	"demotest/douyin-api/proto/favorite"
	"demotest/douyin-api/util"
	"net/http"
	"strconv"

	"github.com/gin-gonic/gin"
	"go.uber.org/zap"
)

// FavoriteList 喜欢列表接口
// 接口：GET /douyin/favorite/list/?token=...&user_id=...
func FavoriteList(ctx *gin.Context) {
	userIdStr := ctx.Query("user_id")
	id, err := strconv.ParseInt(userIdStr, 10, 64)
	if err != nil || id <= 0 {
		ctx.JSON(http.StatusBadRequest, gin.H{
			"status_code": 400,
			"status_msg":  "user_id 参数错误",
		})
		return
	}

	request := &favorite.FavoriteListRequest{
		Token:  ctx.Query("token"),
		UserId: id,
	}
	zap.S().Info("调用FavoriteList，参数：", "uid:", request.UserId)
	rpcCtx, cancel := rpcContext(ctx)
	defer cancel()
	resp, err := favoriteSrvClient.FavoriteList(rpcCtx, request)
	if err != nil {
		zap.S().Errorw("调用FavoriteList接口失败", "msg", err.Error())
		ctx.JSON(http.StatusInternalServerError, gin.H{
			"status_code": 500,
			"status_msg":  "Internal Server Error",
		})
		return
	}

	ctx.JSON(http.StatusOK, gin.H{
		"video_list":  resp.VideoList,
		"status_code": resp.StatusCode,
		"status_msg":  resp.GetStatusMsg(),
	})
}

// FavoriteAction 点赞/取消点赞接口
// 接口：POST /douyin/favorite/action/?token=...&video_id=...&action_type=1或2
func FavoriteAction(ctx *gin.Context) {
	// 鉴权/未登录由路由上的 AuthMiddleware 负责；handler 只从中间件写入的 context 取当前用户 id
	uid, ok := util.CurrentUID(ctx)
	if !ok {
		// 正常路由一定挂有 AuthMiddleware，取不到属于服务器内部配置/代码错误
		ctx.JSON(http.StatusInternalServerError, gin.H{
			"status_code": 500,
			"status_msg":  "服务器内部错误：缺少登录用户信息",
		})
		return
	}

	vid, err := strconv.ParseInt(ctx.Query("video_id"), 10, 64)
	if err != nil || vid <= 0 {
		ctx.JSON(http.StatusBadRequest, gin.H{
			"status_code": 400,
			"status_msg":  "video_id 参数错误",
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

	request := &favorite.FavoriteActionRequest{
		UserId:     uid,
		VideoId:    vid,
		ActionType: int32(actionType),
	}
	zap.S().Info("调用FavoriteAction，参数：", "uid:", request.UserId, "vid:", request.VideoId, "actionType:", request.ActionType)
	rpcCtx, cancel := rpcContext(ctx)
	defer cancel()
	resp, err := favoriteSrvClient.FavoriteAction(rpcCtx, request)
	if err != nil {
		zap.S().Errorw("调用FavoriteAction接口失败", "msg", err.Error())
		ctx.JSON(http.StatusInternalServerError, gin.H{
			"status_code": 500,
			"status_msg":  "Internal Server Error",
		})
		return
	}

	ctx.JSON(http.StatusOK, gin.H{
		"status_code": resp.StatusCode,
		"status_msg":  resp.GetStatusMsg(),
	})
}
