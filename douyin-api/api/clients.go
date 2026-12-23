package api

import (
	"context"
	"time"

	"demotest/common/config"
	"demotest/common/constant"
	cpb "demotest/douyin-api/proto/comment"
	fpb "demotest/douyin-api/proto/favorite"
	mpb "demotest/douyin-api/proto/message"
	rpb "demotest/douyin-api/proto/relation"
	upb "demotest/douyin-api/proto/user"
	vpb "demotest/douyin-api/proto/video"

	"github.com/gin-gonic/gin"
	"go.uber.org/zap"
	"google.golang.org/grpc"
	"google.golang.org/grpc/credentials/insecure"
	"google.golang.org/grpc/keepalive"
)

// 全局复用的 gRPC 客户端与底层连接：进程启动时建立连接，所有请求共用，避免每个请求 Dial/Close 的开销。
// 保留 conn 引用是为了进程优雅退出时能统一 Close。
var (
	favoriteConn         *grpc.ClientConn
	commentConn          *grpc.ClientConn
	baseConn             *grpc.ClientConn
	socialConn           *grpc.ClientConn
	favoriteSrvClient    fpb.FavoriteServiceClient
	commentServiceClient cpb.CommentServiceClient
	baseUserClient       upb.UserServiceClient
	baseVideoClient      vpb.VideoServiceClient
	messageClient        mpb.MessageServerClient
	relationClient       rpb.UserServiceClient
)

// rpcTimeout 是单次 RPC 调用的超时时间。
const rpcTimeout = 10 * time.Second

func dialGRPC(addr, name string) *grpc.ClientConn {
	conn, err := grpc.Dial(
		addr,
		grpc.WithTransportCredentials(insecure.NewCredentials()),
		grpc.WithKeepaliveParams(keepalive.ClientParameters{
			Time:                30 * time.Second,
			Timeout:             10 * time.Second,
			PermitWithoutStream: true,
		}),
		// 上传视频时会通过 gRPC 发送文件字节（最大 200MB），放宽单次消息大小限制
		grpc.WithDefaultCallOptions(
			grpc.MaxCallSendMsgSize(220<<20),
			grpc.MaxCallRecvMsgSize(220<<20),
		),
	)
	if err != nil {
		zap.S().Fatalf("连接 %s(%s) 失败: %v", name, addr, err)
	}
	return conn
}

func init() {
	favoriteConn = dialGRPC(config.FavoriteServiceAddr, constant.FavoriteServiceName)
	favoriteSrvClient = fpb.NewFavoriteServiceClient(favoriteConn)

	commentConn = dialGRPC(config.CommentServiceAddr, constant.CommentServiceName)
	commentServiceClient = cpb.NewCommentServiceClient(commentConn)

	baseConn = dialGRPC(config.BaseServiceAddr, "base-service")
	baseUserClient = upb.NewUserServiceClient(baseConn)
	baseVideoClient = vpb.NewVideoServiceClient(baseConn)

	socialConn = dialGRPC(config.SocialServiceAddr, "social-service")
	messageClient = mpb.NewMessageServerClient(socialConn)
	relationClient = rpb.NewUserServiceClient(socialConn)
}

// CloseClients 关闭所有共享的 gRPC 连接；由 main 在 HTTP 服务优雅退出后调用。
func CloseClients() {
	conns := []*grpc.ClientConn{favoriteConn, commentConn, baseConn, socialConn}
	for _, conn := range conns {
		if conn == nil {
			continue
		}
		if err := conn.Close(); err != nil {
			zap.S().Warnw("关闭 gRPC 连接失败", "err", err)
		}
	}
}

// rpcContext 为一次 gRPC 调用创建带超时的 context，并随 HTTP 请求取消而取消。
func rpcContext(c *gin.Context) (context.Context, context.CancelFunc) {
	return context.WithTimeout(c.Request.Context(), rpcTimeout)
}
