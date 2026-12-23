package globalinit

import (
	"demotest/common/config"
	"demotest/douyin-api/router"
	"fmt"
	"net/http"
	"net/url"
	"os"

	"github.com/gin-gonic/gin"
)

// redactTokenPath 把访问日志 URL 查询串里的敏感参数替换成 REDACTED，避免 JWT/密码/内容泄漏到日志。
func redactTokenPath(rawPath string) string {
	u, err := url.Parse(rawPath)
	if err != nil {
		return rawPath
	}
	q := u.Query()
	changed := false
	for _, key := range []string{"token", "password", "comment_text", "content"} {
		if _, ok := q[key]; ok {
			q.Set(key, "REDACTED")
			changed = true
		}
	}
	if changed {
		u.RawQuery = q.Encode()
	}
	return u.String()
}

// accessLogMiddleware 输出访问日志（格式类似 gin.Default，但对 token/密码/评论/私信内容做了脱敏）。
func accessLogMiddleware() gin.HandlerFunc {
	return gin.LoggerWithConfig(gin.LoggerConfig{
		Formatter: func(param gin.LogFormatterParams) string {
			return fmt.Sprintf("[GIN] %v | %3d | %13v | %15s | %-7s %#v\n%s",
				param.TimeStamp.Format("2006/01/02 - 15:04:05"),
				param.StatusCode, param.Latency, param.ClientIP, param.Method,
				redactTokenPath(param.Path), param.ErrorMessage,
			)
		},
	})
}

// corsMiddleware 允许浏览器跨域调用 API（前端独立域名/端口调试时需要）。
func corsMiddleware() gin.HandlerFunc {
	return func(c *gin.Context) {
		origin := c.GetHeader("Origin")
		if origin == "" {
			origin = "*"
		}
		c.Header("Access-Control-Allow-Origin", origin)
		c.Header("Vary", "Origin")
		c.Header("Access-Control-Allow-Methods", "GET, POST, PUT, DELETE, OPTIONS")
		c.Header("Access-Control-Allow-Headers", "Content-Type, Authorization, X-Requested-With")
		if c.Request.Method == http.MethodOptions {
			c.AbortWithStatus(http.StatusNoContent)
			return
		}
		c.Next()
	}
}

/*
路由的初始化：
  - 创建一个 gin 引擎（*gin.Engine）
  - 建一个空前缀的总路由组 ApiGroup
  - 把总组交给 favorite / comment / user 三个模块的路由注册函数，
    由它们各自建子组并往同一个引擎里注册具体接口
*/
func Routers() *gin.Engine {
	Router := gin.New()
	Router.Use(accessLogMiddleware(), gin.Recovery(), corsMiddleware())

	// 本地存储模式下的媒体文件（视频/封面）通过 /media/... 静态访问
	if err := os.MkdirAll(config.UploadDir, 0o755); err == nil {
		Router.Static("/media", config.UploadDir)
	}

	ApiGroup := Router.Group("")
	router.InitFavoriteRouter(ApiGroup) // 注册点赞相关：/douyin/favorite/...
	router.InitCommentRouter(ApiGroup)  // 注册评论相关：/douyin/comment/...
	router.InitUserRouter(ApiGroup)     // 注册用户/视频/关注/私信相关：/douyin/...
	return Router
}
