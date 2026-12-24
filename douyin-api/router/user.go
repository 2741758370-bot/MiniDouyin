package router

import (
	"demotest/douyin-api/api"
	"demotest/douyin-api/util"
	"demotest/douyin-api/ws"
	"time"

	"github.com/gin-gonic/gin"
	"go.uber.org/zap"
)

/*
user全局的路由信息
需要敏感词过滤的中间件
1.用户注册
2.用户发布视频时候的标题
3.用户发送消息的行为

路由注册格式：组.POST/GET(相对路径, 可选中间件..., 处理函数)
最终路径 = 组前缀 + 相对路径；处理函数按传入顺序组成执行链（中间件先执行）。
*/
func InitUserRouter(Router *gin.RouterGroup) {
	// 在传入的总组（前缀 ""）基础上再建一个前缀为 /douyin 的子组，返回 *gin.RouterGroup。
	// 之后注册的所有路径都会自动带上 /douyin。
	UserRouter := Router.Group("/douyin")

	// 添加CORS中间件，配置路由信息，base-service and social-service路由信息
	zap.S().Info("配置用户相关的url")
	{
		// 用户详情：GET /douyin/user/，先经过 AuthMiddleware 校验登录，再进 api.GetUserDetail
		UserRouter.GET("/user/", util.AuthMiddleware(), api.GetUserDetail) //用户详情
		// 用户注册：POST /douyin/user/register/，先经过 UserRegisterMiddleware（敏感词过滤），再进 api.UserRegister
		// 注意中间件是带括号调用 util.UserRegisterMiddleware()，它返回 gin.HandlerFunc；
		// 处理函数 api.UserRegister 是函数本身（不带括号），作为值传给 gin 保存，等请求到来时再执行。
		UserRouter.POST("/user/register/", util.UserRegisterMiddleware(), api.UserRegister) //注册
		// 用户登录：POST /douyin/user/login/，没有挂中间件，直接进 api.UserLogin
		UserRouter.POST("/user/login/", util.RateLimitIP("login", 10, time.Minute), api.UserLogin) //登录（IP 限流：10次/分钟）
		// 退出登录：POST /douyin/user/logout/，先经过 AuthMiddleware 校验登录，再删除 Redis 中 token
		UserRouter.POST("/user/logout/", util.AuthMiddleware(), api.UserLogout) //退出登录
		//util.AuthMiddleware(),  // 原作者注释掉了鉴权中间件（说明登录/注册等接口目前不做统一 token 校验）

		// 发布视频：POST /douyin/publish/action/，先过发布视频中间件（标题敏感词过滤）
		UserRouter.POST("/publish/action/", util.PublishVideoMiddleware(), api.VideoPublish) //发布视频
		// 视频流：GET /douyin/feed/
		UserRouter.GET("/feed/", api.VideoStream) //视频流信息
		// 用户发布列表：GET /douyin/publish/list/，需要登录
		UserRouter.GET("/publish/list/", util.AuthMiddleware(), api.VideoList) //获取用户发布的视频

		// 关注/取关操作：POST /douyin/relation/action/，需要登录
		UserRouter.POST("/relation/action/", util.AuthMiddleware(), api.UserRelationAction) //用户关注的行为
		// 关注列表：GET /douyin/relation/follow/list/，需要登录
		UserRouter.GET("/relation/follow/list/", util.AuthMiddleware(), api.UserRelationFollowList) //获取用户关注的列表
		// 粉丝列表：GET /douyin/relation/follower/list/，需要登录
		UserRouter.GET("/relation/follower/list/", util.AuthMiddleware(), api.UserRelationFollowerList) //获取用户的粉丝列表
		// 好友列表：GET /douyin/relation/friend/list/，需要登录
		UserRouter.GET("/relation/friend/list/", util.AuthMiddleware(), api.UserRelationFriendList) //获取用户的好友列表

		// 发送消息：POST /douyin/message/action/，先校验登录，再过消息内容敏感词过滤中间件
		UserRouter.POST("/message/action/", util.AuthMiddleware(), util.MessageActionMiddleware(), api.UserMessageAction) //用户发送消息的行为
		// 聊天记录：GET /douyin/message/chat/，需要登录
		UserRouter.GET("/message/chat/", util.AuthMiddleware(), api.UserMessageChat) //获取用户的聊天记录

		// WebSocket 私信实时推送：GET /douyin/ws/?token=...（握手时自行校验 token）
		UserRouter.GET("/ws/", ws.ServeWS)
	}
}
