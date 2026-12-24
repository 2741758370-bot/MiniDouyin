// main.go 是 social-service（社交服务）的进程入口：监听 -ip/-port（默认 127.0.0.1:8886）。
// 在一个 grpc.Server 上注册两个服务：relation（RelationServer）和 message（MessageServer）。
package main

import (
	"context"
	"demotest/common/mq"
	apiutil "demotest/douyin-api/util"
	"demotest/social-service/global"
	"demotest/social-service/handler"
	mpb "demotest/social-service/proto/message"
	vpb "demotest/social-service/proto/relation"
	"flag"
	"fmt"
	"log"
	"net"
	"os"
	"os/signal"
	"syscall"
	"time"

	"google.golang.org/grpc"
	"google.golang.org/grpc/keepalive"
)

func main() {
	IP := flag.String("ip", "127.0.0.1", "ip地址")
	Port := flag.Int("port", 8886, "端口号")
	flag.Parse()

	server := grpc.NewServer(
		grpc.KeepaliveEnforcementPolicy(keepalive.EnforcementPolicy{
			MinTime:             5 * time.Second,
			PermitWithoutStream: true,
		}),
	)
	vpb.RegisterUserServiceServer(server, &handler.RelationServer{})
	mpb.RegisterMessageServerServer(server, &handler.MessageServer{})

	// 初始化敏感词过滤器：服务层校验私信内容，防止绕过 API 中间件直接调 gRPC
	if err := apiutil.InitWordFilter(); err != nil {
		log.Fatalf("social-service 初始化敏感词过滤器失败: %v", err)
	}

	addr := fmt.Sprintf("%s:%d", *IP, *Port)
	lis, err := net.Listen("tcp", addr)
	if err != nil {
		log.Fatalf("social-service 监听 %s 失败: %v", addr, err)
	}
	log.Printf("social-service 启动，监听 %s", addr)

	// 等待 Ctrl+C / SIGTERM
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	// 本地消息表失败重试兜底（只重发 follow.* 事件）
	mq.StartRetryLoop(ctx, global.DB, []string{mq.EventFollowAdd, mq.EventFollowRemove})

	errCh := make(chan error, 1)
	go func() {
		errCh <- server.Serve(lis)
	}()

	select {
	case err := <-errCh:
		if err != nil {
			log.Fatalf("social-service gRPC 异常退出: %v", err)
		}
	case <-ctx.Done():
		log.Println("social-service 收到退出信号，开始优雅退出...")
		done := make(chan struct{})
		go func() {
			server.GracefulStop()
			close(done)
		}()
		select {
		case <-done:
		case <-time.After(5 * time.Second):
			log.Println("social-service 优雅退出超时，强制停止")
			server.Stop()
		}
		if sqlDB, err := global.DB.DB(); err == nil {
			_ = sqlDB.Close()
		}
		_ = global.RS.Close()
		mq.Close()
		log.Println("social-service 已退出")
	}
}
