package router

import (
	"demotest/douyin-api/api"
	"demotest/douyin-api/util"

	"github.com/gin-gonic/gin"
	"go.uber.org/zap"
)

// InitCommentRouter 注册评论模块的路由（服务启动时执行一次）。
// 参数 Router 是 globalinit/router.go 里传入的总路由组（*gin.RouterGroup）。
func InitCommentRouter(Router *gin.RouterGroup) {
	// 建子组，前缀为 /douyin/comment/（最终路径 = 父前缀 + 本前缀 + 子路径）。
	CommentRouter := Router.Group("/douyin/comment/")
	zap.S().Info("配置评论相关的url")
	{
		// 评论操作（发评论/删评论）：POST /douyin/comment/action/
		// 先经过 CommentMiddleware（校验 token、查 Redis、敏感词过滤），再进 api.CommentAction
		CommentRouter.POST("action/", util.CommentMiddleware(), api.CommentAction)
		// 评论列表：GET /douyin/comment/list/，不挂中间件，直接进 api.CommentList
		CommentRouter.GET("list/", api.CommentList)
	}
}
