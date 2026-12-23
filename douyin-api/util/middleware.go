package util

import (
	"demotest/common/config"
	"demotest/common/errcode"
	"net/http"
	"strings"

	"github.com/gin-gonic/gin"
	"go.uber.org/zap"
)

// abortSensitive 写出统一的敏感词拦截响应并中断处理链（内容不合规属于客户端错误 400）。
func abortSensitive(c *gin.Context, searchResult SearchResult) {
	zap.S().Infof("含有敏感词信息:%+v", searchResult)
	c.AbortWithStatusJSON(http.StatusBadRequest, gin.H{
		"status_code": errcode.BadRequest,
		"status_msg":  "内容含有敏感信息！",
	})
}

// rejectSensitive 检查文本是否包含敏感词；命中（或过滤器不可用）时写出响应、Abort 并返回 true。
func rejectSensitive(c *gin.Context, text string) bool {
	if WorldFilter == nil {
		zap.S().Errorw("敏感词过滤器未初始化")
		c.AbortWithStatusJSON(http.StatusInternalServerError, gin.H{
			"status_code": errcode.InternalError,
			"status_msg":  "敏感词过滤器不可用",
		})
		return true
	}
	searchResult := WorldFilter.FindWordsNoUserId(text)
	if len(searchResult.Words) != 0 {
		abortSensitive(c, searchResult)
		return true
	}
	return false
}

// CommentMiddleware 评论操作中间件：校验 token 是否已登录，并对评论内容做敏感词过滤。
func CommentMiddleware() gin.HandlerFunc {
	return func(c *gin.Context) {
		token := c.Query("token")
		if token == "" {
			c.AbortWithStatusJSON(http.StatusUnauthorized, gin.H{
				"status_code": errcode.Unauthorized,
				"status_msg":  "您尚未登录",
			})
			return
		}
		uid, err := VerifyToken(token)
		if err != nil {
			zap.S().Warnw("评论操作 token 校验失败", "err", err)
			c.AbortWithStatusJSON(http.StatusUnauthorized, gin.H{
				"status_code": errcode.Unauthorized,
				"status_msg":  "登录已过期，请重新登录",
			})
			return
		}
		c.Set(ctxUIDKey, uid)

		commentText := c.Query("comment_text")
		if commentText != "" {
			if WorldFilter == nil {
				rejectSensitive(c, commentText)
				return
			}
			searchResult := WorldFilter.FindWords(commentText, uid)
			if len(searchResult.Words) != 0 {
				abortSensitive(c, searchResult)
				return
			}
		}
		c.Next()
	}
}

// UserRegisterMiddleware 用户注册的用户名敏感词过滤（不需要 token）。
func UserRegisterMiddleware() gin.HandlerFunc {
	return func(c *gin.Context) {
		if rejectSensitive(c, c.Query("username")) {
			return
		}
		c.Next()
	}
}

// PublishVideoMiddleware 发布视频中间件：
// 先限制请求体大小并解析 multipart 表单，再对标题做敏感词过滤。
func PublishVideoMiddleware() gin.HandlerFunc {
	return func(c *gin.Context) {
		// 限制整个请求体大小，防止超大文件打满磁盘/内存。
		c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, config.MaxUploadSize)
		if err := c.Request.ParseMultipartForm(config.MaxMultipartMemory); err != nil {
			zap.S().Warnw("解析上传表单失败", "err", err)
			c.AbortWithStatusJSON(http.StatusBadRequest, gin.H{
				"status_code": errcode.BadRequest,
				"status_msg":  "解析上传表单失败或文件过大",
			})
			return
		}
		title := strings.TrimSpace(c.Request.FormValue("title"))
		if rejectSensitive(c, title) {
			return
		}
		c.Next()
	}
}

// MessageActionMiddleware 发送私信的内容敏感词过滤。
func MessageActionMiddleware() gin.HandlerFunc {
	return func(c *gin.Context) {
		if rejectSensitive(c, c.Query("content")) {
			return
		}
		c.Next()
	}
}
