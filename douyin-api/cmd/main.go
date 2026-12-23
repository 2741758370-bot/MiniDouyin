// douyin-api 的启动入口：对外提供 HTTP 接口（gin），内部通过 gRPC 调用各个业务微服务。
package main

import (
	"context"
	"demotest/common/config"
	"demotest/common/redisutil"
	"demotest/douyin-api/api"
	"demotest/douyin-api/global"
	"demotest/douyin-api/globalinit"
	"demotest/douyin-api/util"
	"errors"
	"fmt"
	"net/http"
	_ "net/http/pprof" // 空白导入：init() 向 http.DefaultServeMux 注册 /debug/pprof/... 路由
	"os"
	"os/signal"
	"strings"
	"syscall"
	"time"

	"go.uber.org/zap"
)

// startPProfServer 在后台启动 pprof 性能分析 HTTP 服务（地址由 PPROF_ADDR 配置，默认 127.0.0.1:6060）。
// 设置 PPROF_ADDR=off 可关闭；pprof 启动失败不影响主服务（只打 Warn 日志）。
func startPProfServer() *http.Server {
	addr := config.PprofAddr
	if addr == "" || strings.EqualFold(addr, "off") {
		zap.S().Info("pprof 服务已关闭")
		return nil
	}

	srv := &http.Server{Addr: addr, Handler: nil}
	go func() {
		zap.S().Infof("启动 pprof 服务: %s", addr)
		if err := srv.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
			zap.S().Warnw("启动 pprof 服务失败（不影响主服务）", "addr", addr, "err", err)
		}
	}()
	return srv
}

func main() {
	globalinit.InitLogger()

	// 初始化 routers：创建 gin 引擎，并把所有路由（方法+路径 -> 处理函数）注册好
	routers := globalinit.Routers()
	// 初始化 redis：把 MySQL 中的计数加载到 Redis，并启动每 5 秒一次的回写 goroutine；
	// 返回的 stop 函数在优雅退出时调用，用于停止回写 goroutine。
	stopRedis := redisutil.InitRedisData(config.RedisUpdateTime * time.Second)
	// 初始化敏感词过滤器：读取词库文件，构建字典树，供各中间件过滤敏感词
	if err := util.InitWordFilter(); err != nil {
		zap.S().Fatalf("初始化敏感词过滤器失败: %v", err)
	}
	// pprof 性能监控（可通过 PPROF_ADDR 配置/关闭）
	pprofSrv := startPProfServer()

	srv := &http.Server{
		Addr:    fmt.Sprintf(":%d", config.APIPort),
		Handler: routers,
	}
	go func() {
		zap.S().Infof("启动服务器,端口: %d", config.APIPort)
		if err := srv.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
			zap.S().Fatalf("启动失败: %v", err)
		}
	}()

	// 阻塞等待 Ctrl+C (SIGINT) 或 kill (SIGTERM)
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	<-ctx.Done()

	zap.S().Info("收到退出信号，开始优雅退出...")
	shutdownCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	// 1) 停止接收新请求，等待在途请求处理完（最多 5 秒）
	if err := srv.Shutdown(shutdownCtx); err != nil {
		zap.S().Warnw("HTTP 服务关闭超时", "err", err)
	}
	// 2) 停止 pprof 服务
	if pprofSrv != nil {
		_ = pprofSrv.Shutdown(shutdownCtx)
	}
	// 3) 停止 Redis 计数回写 goroutine（ticker 才会真正 Stop）
	stopRedis()
	// 4) 关闭下游 gRPC 连接
	api.CloseClients()
	// 5) 关闭 MySQL 连接池和 Redis 客户端
	if sqlDB, err := global.DB.DB(); err == nil {
		_ = sqlDB.Close()
	}
	_ = global.RS.Close()
	// 6) 刷新日志缓冲
	_ = zap.L().Sync()
	zap.S().Info("服务已退出")
}
