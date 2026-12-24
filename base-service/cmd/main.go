package main

import (
	"context"
	"demotest/base-service/global"
	"demotest/base-service/handler"
	pb "demotest/base-service/proto"
	vpb "demotest/base-service/videoproto"
	"demotest/common/config"
	"demotest/common/mq"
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
	Port := flag.Int("port", 8887, "端口号")
	flag.Parse()

	server := grpc.NewServer(
		grpc.KeepaliveEnforcementPolicy(keepalive.EnforcementPolicy{
			MinTime:             5 * time.Second, // 服务器在收到 keep-alive ping 后的最小等待时间
			PermitWithoutStream: true,            // 允许在没有活动流的情况下发送 keep-alive ping
		}),
		// 视频上传通过 gRPC 传输文件字节，放宽接收消息大小上限（略大于 200MB 上传限制）
		grpc.MaxRecvMsgSize(220<<20),
	)
	pb.RegisterUserServiceServer(server, &handler.UserServe{})
	vpb.RegisterVideoServiceServer(server, &handler.VideoServe{})

	addr := fmt.Sprintf("%s:%d", *IP, *Port)
	lis, err := net.Listen("tcp", addr)
	if err != nil {
		log.Fatalf("监听 %s 失败: %v", addr, err)
	}
	log.Printf("base-service 启动，监听 %s", addr)

	// 等待 Ctrl+C (SIGINT) 或 kill (SIGTERM)
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	// 视频封面异步处理 worker pool（固定数量 goroutine，限制并发 ffmpeg）
	videoPool := handler.StartVideoWorkerPool(ctx, config.VideoWorkers)

	// 本地消息表兜底重试（视频封面任务）
	mq.StartRetryLoop(ctx, global.DB, []string{mq.EventVideoProcess})

	// 启动 RabbitMQ 消费者：点赞/评论/关注计数事件
	go func() {
		if err := mq.RunConsumer(ctx, mq.QueueName, mq.CountConsumerTag, 1, handler.HandleCountEvent); err != nil && ctx.Err() == nil {
			log.Printf("计数事件 MQ 消费者异常退出: %v", err)
		}
	}()

	// 启动 RabbitMQ 消费者：视频封面异步处理事件（prefetch 与 worker 数一致）
	prefetch := config.VideoWorkers
	if prefetch <= 0 {
		prefetch = 1
	}
	go func() {
		if err := mq.RunConsumer(ctx, mq.VideoQueueName, mq.VideoConsumerTag, prefetch, handler.HandleVideoProcessEvent(videoPool)); err != nil && ctx.Err() == nil {
			log.Printf("视频处理 MQ 消费者异常退出: %v", err)
		}
	}()

	// 为历史 cover_url 为空的本地视频补发封面处理任务（每视频只尝试一次）
	go handler.BackfillMissingCovers(ctx)

	errCh := make(chan error, 1)
	go func() {
		errCh <- server.Serve(lis)
	}()

	select {
	case err := <-errCh:
		if err != nil {
			log.Fatalf("gRPC 服务异常退出: %v", err)
		}
	case <-ctx.Done():
		log.Println("收到退出信号，开始优雅退出...")
		// GracefulStop 会停止接收新 RPC 并等待在途 RPC 完成；超过 5 秒则强制 Stop 兜底
		done := make(chan struct{})
		go func() {
			server.GracefulStop()
			close(done)
		}()
		select {
		case <-done:
		case <-time.After(5 * time.Second):
			log.Println("优雅退出超时，强制停止")
			server.Stop()
		}

		if sqlDB, err := global.DB.DB(); err == nil {
			_ = sqlDB.Close()
		}
		_ = global.RS.Close()
		mq.Close()
		log.Println("base-service 已退出")
	}
}
