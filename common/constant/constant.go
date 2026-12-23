// Package constant 存放跨服务共享的通用常量（服务名、通用提示文案等）。
// 业务状态码见 common/errcode，运行配置见 common/config。
package constant

const (
	ErrorMsg   = "网络异常~请稍后" // 通用错误提示文案
	SuccessMsg = "ok"       // 通用成功提示文案

	FavoriteServiceName = "FavoriteService"
	VideoServiceName    = "VideoService"
	CommentServiceName  = "CommentService"
	UserServiceName     = "UserService"

	UserNotExist     = "用户不存在"
	UserExistErrMsg  = "查找用户错误"
	VideoNotExist    = "视频不存在"
	VideoExistErrMsg = "查找视频错误"
)
