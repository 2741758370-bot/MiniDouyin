package router

import (
	"demotest/douyin-api/api"
	"demotest/douyin-api/util"
	"github.com/gin-gonic/gin"
	"go.uber.org/zap"
)

// InitFavoriteRouter 注册点赞（喜欢）模块的路由。
// 参数 Router 是 globalinit/router.go 里传进来的总路由组（*gin.RouterGroup）。
// 注意：这个函数在服务启动时执行一次，只做“登记路由”，不会执行业务处理函数。
func InitFavoriteRouter(Router *gin.RouterGroup) {
	// 建子组：前缀 = 父组前缀("") + "/douyin/favorite/"；返回新的 *gin.RouterGroup。
	FavoriteRouter := Router.Group("/douyin/favorite/")
	zap.S().Info("配置点赞相关的url")
	{
		// 点赞/取消点赞：POST /douyin/favorite/action/
		// 处理链：[util.AuthMiddleware() 返回的中间件, api.FavoriteAction]
		// 注意 AuthMiddleware 带括号（调用后返回中间件函数），FavoriteAction 不带括号（直接传函数值）。
		FavoriteRouter.POST("action/", util.AuthMiddleware(), api.FavoriteAction)
		// 喜欢列表：GET /douyin/favorite/list/，同样先经过 AuthMiddleware
		FavoriteRouter.GET("list/", util.AuthMiddleware(), api.FavoriteList)
	}
}
