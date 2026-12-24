// comment.go 是评论服务（CommentService）的独立进程入口：监听 config.CommentServiceAddr（默认 127.0.0.1:8882）。
// 启动方式：go run interaction-service/server/comment/comment.go
package main

import (
	"context"
	"demotest/common/config"
	"demotest/common/constant"
	"demotest/common/mq"
	apiutil "demotest/douyin-api/util"
	"demotest/interaction-service/dao"
	"demotest/interaction-service/global"
	"demotest/interaction-service/handler"
	"demotest/interaction-service/proto/comment"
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
	comment.RegisterCommentServiceServer(server, &handler.CommentService{})

	listen, err := net.Listen("tcp", config.CommentServiceAddr)
	if err != nil {
		log.Fatalf("comment 服务监听 %s 失败: %v", config.CommentServiceAddr, err)
	}
	// 初始化 gorm-gen 生成的全局 DAO（必须在 Serve 之前完成）
	dao.SetDefault(global.DB)
	// 初始化敏感词过滤器：服务层也要校验评论内容，防止绕过 API 中间件直接调 gRPC
	if err := apiutil.InitWordFilter(); err != nil {
		log.Fatalf("comment 初始化敏感词过滤器失败: %v", err)
	}

	global.ConsoleLogger.Info(constant.CommentServiceName, zap.String("Addr: ", config.CommentServiceAddr))
	global.InfoLogger.Info(constant.CommentServiceName, zap.String("Addr: ", config.CommentServiceAddr))
	log.Printf("comment 服务启动，监听 %s", config.CommentServiceAddr)

	// 等待 Ctrl+C / SIGTERM
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	// 本地消息表失败重试兜底（只重发 comment.* 事件）
	mq.StartRetryLoop(ctx, global.DB, []string{mq.EventCommentAdd, mq.EventCommentDelete})

	errCh := make(chan error, 1)
	go func() {
		errCh <- server.Serve(listen)
	}()

	select {
	case err := <-errCh:
		if err != nil {
			log.Fatalf("comment gRPC 服务异常退出: %v", err)
		}
	case <-ctx.Done():
		log.Println("comment 收到退出信号，开始优雅退出...")
		done := make(chan struct{})
		go func() {
			server.GracefulStop()
			close(done)
		}()
		select {
		case <-done:
		case <-time.After(5 * time.Second):
			log.Println("comment 优雅退出超时，强制停止")
			server.Stop()
		}
		if sqlDB, err := global.DB.DB(); err == nil {
			_ = sqlDB.Close()
		}
		_ = global.RS.Close()
		mq.Close()
		global.SyncLoggers()
		log.Println("comment 服务已退出")
	}
}
