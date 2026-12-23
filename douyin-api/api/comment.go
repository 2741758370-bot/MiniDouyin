package api

import (
	"demotest/douyin-api/proto/comment"
	"demotest/douyin-api/util"
	"net/http"
	"strconv"
	"strings"

	"github.com/gin-gonic/gin"
	"go.uber.org/zap"
)

// CommentAction 评论操作接口（发评论 / 删评论）
// 接口：POST /douyin/comment/action/
// 路由上先挂了 CommentMiddleware（校验 token、敏感词过滤）。
// 参数：token、video_id、action_type（1=发评论，2=删评论）；发评论带 comment_text，删评论带 comment_id。
func CommentAction(ctx *gin.Context) {
	// 鉴权/未登录由路由上的 CommentMiddleware 负责；handler 只从中间件写入的 context 取当前用户 id
	uid, ok := util.CurrentUID(ctx)
	if !ok {
		// 正常路由一定挂有 CommentMiddleware，取不到属于服务器内部配置/代码错误
		ctx.JSON(http.StatusInternalServerError, gin.H{
			"status_code": 500,
			"status_msg":  "服务器内部错误：缺少登录用户信息",
		})
		return
	}

	vidStr := ctx.Query("video_id")
	actionTypeStr := ctx.Query("action_type")
	if vidStr == "" || actionTypeStr == "" {
		ctx.JSON(http.StatusBadRequest, gin.H{
			"status_code": 400,
			"status_msg":  "缺少 video_id 或 action_type 参数",
		})
		return
	}
	vid, err := strconv.ParseInt(vidStr, 10, 64)
	if err != nil || vid <= 0 {
		ctx.JSON(http.StatusBadRequest, gin.H{
			"status_code": 400,
			"status_msg":  "video_id 参数错误",
		})
		return
	}
	actionType, err := strconv.ParseInt(actionTypeStr, 10, 64)
	if err != nil {
		ctx.JSON(http.StatusBadRequest, gin.H{
			"status_code": 400,
			"status_msg":  "action_type 参数错误",
		})
		return
	}

	req := &comment.CommentActionRequest{
		Token:      ctx.Query("token"),
		UserId:     uid,
		VideoId:    vid,
		ActionType: actionType,
	}

	if actionType == 1 {
		commentText := ctx.Query("comment_text")
		if strings.TrimSpace(commentText) == "" {
			ctx.JSON(http.StatusBadRequest, gin.H{
				"status_code": 400,
				"status_msg":  "comment_text 不能为空",
			})
			return
		}
		req.CommentText = &commentText
	} else if actionType == 2 {
		commentIDStr := ctx.Query("comment_id")
		if commentIDStr == "" {
			ctx.JSON(http.StatusBadRequest, gin.H{
				"status_code": 400,
				"status_msg":  "comment_id 不能为空",
			})
			return
		}
		if _, err := strconv.ParseInt(commentIDStr, 10, 64); err != nil {
			ctx.JSON(http.StatusBadRequest, gin.H{
				"status_code": 400,
				"status_msg":  "comment_id 参数错误",
			})
			return
		}
		req.CommentId = &commentIDStr
	} else {
		ctx.JSON(http.StatusBadRequest, gin.H{
			"status_code": 400,
			"status_msg":  "action_type 只能为 1 或 2",
		})
		return
	}

	zap.S().Info("调用CommentAction，参数：", "uid:", req.UserId, "vid:", req.VideoId, "actionType:", req.ActionType)
	rpcCtx, cancel := rpcContext(ctx)
	defer cancel()
	resp, err := commentServiceClient.CommentAction(rpcCtx, req)
	if err != nil {
		zap.S().Errorw("CommentAction调用失败", "msg", err.Error())
		ctx.JSON(http.StatusInternalServerError, gin.H{
			"status_code": 500,
			"status_msg":  "Internal Server Error",
		})
		return
	}

	ctx.JSON(http.StatusOK, gin.H{
		"status_code": resp.StatusCode,
		"status_msg":  resp.StatusMsg,
		"comment":     resp.Comment,
	})
}

// CommentList 评论列表接口
// 接口：GET /douyin/comment/list/?token=...&video_id=...
func CommentList(ctx *gin.Context) {
	vid, err := strconv.ParseInt(ctx.Query("video_id"), 10, 64)
	if err != nil || vid <= 0 {
		ctx.JSON(http.StatusBadRequest, gin.H{
			"status_code": 400,
			"status_msg":  "video_id 参数错误",
		})
		return
	}

	request := &comment.CommentListRequest{
		Token:   ctx.Query("token"),
		VideoId: vid,
	}
	zap.S().Info("调用CommentList，参数：token:", request.Token, "vid:", request.VideoId)
	rpcCtx, cancel := rpcContext(ctx)
	defer cancel()
	resp, err := commentServiceClient.CommentList(rpcCtx, request)
	if err != nil {
		zap.S().Errorw("调用CommentList失败", "msg", err.Error())
		ctx.JSON(http.StatusInternalServerError, gin.H{
			"status_code": 500,
			"status_msg":  "Internal Server Error",
		})
		return
	}

	ctx.JSON(http.StatusOK, gin.H{
		"status_code":  resp.StatusCode,
		"status_msg":   resp.StatusMsg,
		"comment_list": resp.CommentList,
	})
}
