// Package errcode 定义全项目统一的业务状态码（响应体中的 status_code）。
//
// 约定：
//   - 0 表示成功；
//   - 4xx 表示客户端 / 业务状态问题（参数错误、未登录、无权限、资源不存在等）；
//   - 500 表示服务端内部错误（数据库、Redis、内部调用失败等）。
//
// API 层 HTTP 状态码与业务码保持同样的语义；gRPC 服务层把业务码放在响应体的 StatusCode 字段里。
package errcode

const (
	Success = 0 // 成功

	BadRequest   = 400 // 参数错误、内容不合规、重复操作或当前业务状态不允许
	Unauthorized = 401 // 未登录、token 无效或已过期
	Forbidden    = 403 // 无权限执行该操作
	NotFound     = 404 // 用户/视频/评论等资源不存在

	TooManyRequests = 429 // 请求过于频繁，触发限流

	InternalError = 500 // 数据库/Redis/服务内部错误
)
