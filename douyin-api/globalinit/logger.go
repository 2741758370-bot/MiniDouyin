// Package globalinit 负责 douyin-api 启动阶段的初始化工作（日志、路由等）。
package globalinit

import "go.uber.org/zap"

// InitLogger 初始化全局日志。
func InitLogger() {
	logger, err := zap.NewDevelopment()
	if err != nil {
		panic("初始化日志失败: " + err.Error())
	}
	zap.ReplaceGlobals(logger)
}
