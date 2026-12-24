// favorite.go 是点赞服务（FavoriteService）的独立进程入口：监听 config.FavoriteServiceAddr（默认 127.0.0.1:8881）。
// 启动方式：go run interaction-service/server/favorite/favorite.go
package main

import (
	"context"
	"demotest/common/config"
	"demotest/common/constant"
	"demotest/common/mq"
	"demotest/interaction-service/dao"
	"demotest/interaction-service/global"
	"demotest/interaction-service/handler"
	"demotest/interaction-service/proto/favorite"
	"log"
	"net"
	"os"
	"os/signal"
	"syscall"
	"time"

	"go.uber.org/zap"
	"google.golang.org/grpc"
	"google.golang.org/grpc/keepalive"
)

func main() {
	server := grpc.NewServer(
		grpc.KeepaliveEnforcementPolicy(keepalive.EnforcementPolicy{
			MinTime:             5 * time.Second,
			PermitWithoutStream: true,
		}),
	)
	favorite.RegisterFavoriteServiceServer(server, &handler.FavoriteService{})

	listen, err := net.Listen("tcp", config.FavoriteServiceAddr)
	if err != nil {
		log.Fatalf("favorite 服务监听 %s 失败: %v", config.FavoriteServiceAddr, err)
	}
	// 初始化 gorm-gen 生成的全局 DAO（必须在处理请求前调用）
	dao.SetDefault(global.DB)

	global.ConsoleLogger.Info(constant.FavoriteServiceName, zap.String("Addr: ", config.FavoriteServiceAddr))
	global.InfoLogger.Info(constant.FavoriteServiceName, zap.String("Addr: ", config.FavoriteServiceAddr))
	log.Printf("favorite 服务启动，监听 %s", config.FavoriteServiceAddr)

	// 等待 Ctrl+C / SIGTERM
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	// 本地消息表失败重试兜底（只重发 favorite.* 事件）
	mq.StartRetryLoop(ctx, global.DB, []string{mq.EventFavoriteLike, mq.EventFavoriteUnlike})

	errCh := make(chan error, 1)
	go func() {
		errCh <- server.Serve(listen)
	}()

	select {
	case err := <-errCh:
		if err != nil {
			log.Fatalf("favorite gRPC 服务异常退出: %v", err)
		}
	case <-ctx.Done():
		log.Println("favorite 收到退出信号，开始优雅退出...")
		done := make(chan struct{})
		go func() {
			server.GracefulStop()
			close(done)
		}()
		select {
		case <-done:
		case <-time.After(5 * time.Second):
			log.Println("favorite 优雅退出超时，强制停止")
			server.Stop()
		}
		if sqlDB, err := global.DB.DB(); err == nil {
			_ = sqlDB.Close()
		}
		_ = global.RS.Close()
		mq.Close()
		global.SyncLoggers()
		log.Println("favorite 服务已退出")
	}
}
