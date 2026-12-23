package api

import (
	"context"
	"demotest/common/config"
	vpb "demotest/douyin-api/proto/video"
	"demotest/douyin-api/util"
	"io"
	"net/http"
	"path/filepath"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/gin-gonic/gin"
	"go.uber.org/zap"
)

/*
视频发布的接口
接口：POST /douyin/publish/action/
路由上先挂了 PublishVideoMiddleware（限制大小、解析表单、标题敏感词过滤）。
表单字段（multipart/form-data）：token、title、data（视频文件）。

本接口不再在 API 层直接写库/调七牛/ffmpeg，而是：
 1. 校验 token、读取 multipart 文件到内存（限制 200MB）；
 2. 通过 gRPC 调用 base-service 的 VideoService.VideoPublish（Data 传文件字节）；
 3. base-service 负责存储（local/qiniu）、截封面、写 MySQL、初始化 Redis 计数，返回状态码。
*/
func VideoPublish(c *gin.Context) {
	token := c.Request.FormValue("token")
	title := strings.TrimSpace(c.Request.FormValue("title"))
	if !utf8.ValidString(title) {
		c.JSON(http.StatusBadRequest, gin.H{"status_code": 400, "status_msg": "标题编码不是有效的 UTF-8"})
		return
	}

	if token == "" {
		c.JSON(http.StatusUnauthorized, gin.H{"status_code": 401, "status_msg": "您尚未登录"})
		return
	}
	if _, err := util.VerifyToken(token); err != nil {
		zap.S().Warnw("上传视频 token 校验失败", "err", err)
		c.JSON(http.StatusUnauthorized, gin.H{"status_code": 401, "status_msg": "登录已过期，请重新登录"})
		return
	}

	file, handler, err := c.Request.FormFile("data")
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"status_code": 400, "status_msg": "缺少视频文件(data)"})
		return
	}
	defer file.Close()
	if handler.Size <= 0 {
		c.JSON(http.StatusBadRequest, gin.H{"status_code": 400, "status_msg": "视频文件为空"})
		return
	}
	if handler.Size > config.MaxUploadSize {
		c.JSON(http.StatusBadRequest, gin.H{"status_code": 400, "status_msg": "视频文件过大"})
		return
	}
	ext := strings.ToLower(filepath.Ext(filepath.Base(handler.Filename)))
	allowedExt := map[string]bool{".mp4": true, ".mov": true, ".webm": true, ".avi": true, ".mkv": true, ".flv": true}
	if !allowedExt[ext] {
		c.JSON(http.StatusBadRequest, gin.H{"status_code": 400, "status_msg": "不支持的视频格式"})
		return
	}

	data, err := io.ReadAll(file)
	if err != nil {
		zap.S().Errorw("读取上传文件失败", "err", err)
		c.JSON(http.StatusInternalServerError, gin.H{"status_code": 500, "status_msg": "读取上传文件失败"})
		return
	}
	if len(data) == 0 || int64(len(data)) > config.MaxUploadSize {
		c.JSON(http.StatusBadRequest, gin.H{"status_code": 400, "status_msg": "视频文件为空或过大"})
		return
	}

	// 上传可能较慢，单独给 2 分钟超时
	rpcCtx, cancel := context.WithTimeout(c.Request.Context(), 2*time.Minute)
	defer cancel()
	resp, err := baseVideoClient.VideoPublish(rpcCtx, &vpb.PublishReq{
		Token: token,
		Title: title,
		Data:  data,
	})
	if err != nil {
		zap.S().Errorw("[api]调用【VideoPublish】接口失败", "err", err)
		c.JSON(http.StatusInternalServerError, gin.H{"status_code": 500, "status_msg": "Internal Server Error"})
		return
	}

	statusHTTP := http.StatusOK
	bizCode := 0
	switch resp.StatusCode {
	case "", "0", "200":
		bizCode = 0
	case "400":
		statusHTTP = http.StatusBadRequest
		bizCode = 400
	case "401":
		statusHTTP = http.StatusUnauthorized
		bizCode = 401
	default:
		statusHTTP = http.StatusInternalServerError
		if n, perr := strconv.Atoi(resp.StatusCode); perr == nil {
			bizCode = n
		} else {
			bizCode = 500
		}
	}
	msg := resp.StatusMessage
	if msg == "" && bizCode == 0 {
		msg = "success"
	}
	body := gin.H{"status_code": bizCode, "status_msg": msg}
	if bizCode == 0 {
		body["message"] = "视频上传成功！"
	}
	c.JSON(statusHTTP, body)
}

/*
视频流接口：GET /douyin/feed/?latest_time=...&token=...
*/
func VideoStream(ctx *gin.Context) {
	latestTimeStr := ctx.Query("latest_time")
	var timestamp int64
	if latestTimeStr != "" && latestTimeStr != "0" {
		ts, err := strconv.ParseInt(latestTimeStr, 10, 64)
		if err != nil || ts < 0 {
			ctx.JSON(http.StatusBadRequest, gin.H{
				"status_code": 400,
				"status_msg":  "latest_time 参数错误",
			})
			return
		}
		timestamp = ts
	}

	zap.S().Info("[api]开始调用【VideoStream】方法")
	rpcCtx, cancel := rpcContext(ctx)
	defer cancel()
	resp, err := baseVideoClient.VideoStream(rpcCtx, &vpb.VideoStreamReq{
		Token:      ctx.Query("token"),
		LatestTime: timestamp,
	})
	if err != nil {
		zap.S().Errorw("[api]调用【VideoStream】接口失败", "msg", err.Error())
		ctx.JSON(http.StatusInternalServerError, gin.H{
			"status_code": 500,
			"status_msg":  "Internal Server Error",
		})
		return
	}

	// is_favorite 已由 base-service 按当前 token 用户批量查询 favorites 表后填好
	ctx.JSON(http.StatusOK, gin.H{
		"next_time":   resp.NextTime,
		"status_code": resp.StatusCode,
		"status_msg":  resp.StatusMsg,
		"video_list":  resp.VideoList,
	})
}

/*
用户发布的视频列表：GET /douyin/publish/list/?token=...&user_id=...
*/
func VideoList(ctx *gin.Context) {
	zap.S().Info("[api]开始调用【VideoList】方法")
	userID := ctx.Query("user_id")
	if _, err := strconv.ParseInt(userID, 10, 64); err != nil {
		ctx.JSON(http.StatusBadRequest, gin.H{
			"status_code": 400,
			"status_msg":  "user_id 参数错误",
		})
		return
	}

	rpcCtx, cancel := rpcContext(ctx)
	defer cancel()
	resp, err := baseVideoClient.VideoList(rpcCtx, &vpb.VideoListReq{
		Token:  ctx.Query("token"),
		UserId: userID,
	})
	if err != nil {
		zap.S().Errorw("[api]调用【VideoList】接口失败", "msg", err.Error())
		ctx.JSON(http.StatusInternalServerError, gin.H{
			"status_code": 500,
			"status_msg":  "Internal Server Error",
		})
		return
	}
	ctx.JSON(http.StatusOK, gin.H{
		"status_code": resp.StatusCode,
		"status_msg":  resp.StatusMsg,
		"video_list":  resp.VideoList,
	})
}
