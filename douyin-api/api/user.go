package api

import (
	"demotest/douyin-api/global"
	"demotest/douyin-api/proto/user"
	"demotest/douyin-api/util"
	"demotest/douyin-api/ws"
	"net/http"
	"strconv"
	"strings"

	"github.com/gin-gonic/gin"
	"go.uber.org/zap"
)

/*
用户的详情
接口：GET /douyin/user/
查询参数：user_id、token（路由上有 AuthMiddleware 校验 token）
*/
func GetUserDetail(ctx *gin.Context) {
	zap.S().Info("开始进入GetUserDetail方法")
	userIDStr := ctx.Query("user_id")
	if _, err := strconv.ParseInt(userIDStr, 10, 64); err != nil {
		ctx.JSON(http.StatusBadRequest, gin.H{
			"status_code": 400,
			"status_msg":  "user_id 参数错误",
		})
		return
	}

	rpcCtx, cancel := rpcContext(ctx)
	defer cancel()
	resp, err := baseUserClient.UserDetail(rpcCtx, &user.DetailRep{
		UserId: userIDStr,
		Token:  ctx.Query("token"),
	})
	if err != nil {
		zap.S().Errorw("[api]调用【GetUserDetail】接口失败", "msg", err.Error())
		ctx.JSON(http.StatusInternalServerError, gin.H{
			"status_code": 500,
			"status_msg":  "Internal Server Error",
		})
		return
	}

	statusMsg := resp.StatusMsg
	if statusMsg == "" && resp.StatusCode == 0 {
		statusMsg = "success"
	}
	ctx.JSON(http.StatusOK, gin.H{
		"status_code": resp.StatusCode,
		"status_msg":  statusMsg,
		"user":        resp.User,
	})
}

// credentials 用于从 JSON / 表单请求体读取注册登录参数。
type credentials struct {
	Username string `json:"username" form:"username"`
	Password string `json:"password" form:"password"`
}

// readCredentials 读取注册/登录的用户名和密码：
// 优先 JSON 请求体，其次表单请求体（application/x-www-form-urlencoded / multipart），
// 最后兼容旧的 URL Query 写法（仅为兼容旧测试/旧客户端保留）。
func readCredentials(ctx *gin.Context) (string, string) {
	contentType := ctx.GetHeader("Content-Type")
	if strings.HasPrefix(strings.ToLower(contentType), "application/json") {
		var req credentials
		if err := ctx.ShouldBindJSON(&req); err == nil && (req.Username != "" || req.Password != "") {
			return strings.TrimSpace(req.Username), req.Password
		}
	}
	username := ctx.PostForm("username")
	password := ctx.PostForm("password")
	if username == "" && password == "" {
		username = ctx.Query("username")
		password = ctx.Query("password")
	}
	return strings.TrimSpace(username), password
}

/*
用户的注册接口
接口：POST /douyin/user/register/
参数：username、password 优先从请求体读取（JSON 或表单），兼容 URL Query
*/
func UserRegister(ctx *gin.Context) {
	zap.S().Info("[api]开始调用【UserRegister】方法")
	username, password := readCredentials(ctx)
	if username == "" || password == "" {
		ctx.JSON(http.StatusBadRequest, gin.H{
			"status_code": 400,
			"status_msg":  "用户名和密码不能为空",
		})
		return
	}

	rpcCtx, cancel := rpcContext(ctx)
	defer cancel()
	resp, err := baseUserClient.UserRegister(rpcCtx, &user.RegisterReq{
		Username: username,
		Password: password,
	})
	if err != nil {
		zap.S().Errorw("[api]调用【UserRegister】接口失败", "msg", err.Error())
		ctx.JSON(http.StatusInternalServerError, gin.H{
			"status_code": 500,
			"status_msg":  "Internal Server Error",
		})
		return
	}
	ctx.JSON(http.StatusOK, gin.H{
		"status_code": resp.StatusCode,
		"status_msg":  resp.StatusMsg,
		"user_id":     resp.UserId,
		"token":       resp.Token,
	})
}

/*
用户的登录接口
接口：POST /douyin/user/login/
参数：username、password 优先从请求体读取（JSON 或表单），兼容 URL Query
*/
func UserLogin(ctx *gin.Context) {
	zap.S().Info("[api]开始调用【UserLogin】方法")
	username, password := readCredentials(ctx)
	if username == "" || password == "" {
		ctx.JSON(http.StatusBadRequest, gin.H{
			"status_code": 400,
			"status_msg":  "用户名和密码不能为空",
		})
		return
	}

	rpcCtx, cancel := rpcContext(ctx)
	defer cancel()
	resp, err := baseUserClient.UserLogin(rpcCtx, &user.LoginReq{
		Username: username,
		Password: password,
	})
	if err != nil {
		zap.S().Errorw("[api]调用【UserLogin】接口失败", "msg", err.Error())
		ctx.JSON(http.StatusInternalServerError, gin.H{
			"status_code": 500,
			"status_msg":  "Internal Server Error",
		})
		return
	}
	ctx.JSON(http.StatusOK, gin.H{
		"status_code": resp.StatusCode,
		"status_msg":  resp.StatusMsg,
		"user_id":     resp.UserId,
		"token":       resp.Token,
	})
}

/*
退出登录接口
接口：POST /douyin/user/logout/
参数：token（路由上 AuthMiddleware 已校验 JWT 和 Redis 登录态）
功能：删除 Redis 中 token -> uid 映射，使当前 token 立即失效
*/
func UserLogout(ctx *gin.Context) {
	token := ctx.Query("token")
	if token == "" {
		ctx.JSON(http.StatusUnauthorized, gin.H{
			"status_code": 401,
			"status_msg":  "您尚未登录",
		})
		return
	}
	if err := global.RS.Del(token).Err(); err != nil {
		zap.S().Errorw("退出登录删除 token 失败", "err", err)
		ctx.JSON(http.StatusInternalServerError, gin.H{
			"status_code": 500,
			"status_msg":  "退出登录失败，请稍后重试",
		})
		return
	}
	// 退出登录后断开该用户所有已建立的 WebSocket 连接
	if uid, ok := util.CurrentUID(ctx); ok {
		ws.DefaultHub.CloseUser(uid)
	}
	ctx.JSON(http.StatusOK, gin.H{
		"status_code": 0,
		"status_msg":  "退出成功",
	})
}
