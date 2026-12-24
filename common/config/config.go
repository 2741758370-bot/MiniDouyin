// Package config 集中管理全项目的运行配置（MySQL/Redis/JWT/七牛/服务地址/上传/日志等）。
//
// 配置来源优先级：系统环境变量 / 容器注入 > .env 文件 > 代码默认值。
// 本地开发在项目根目录创建 .env（参考 .env.example）；.env 不提交到 git。
// 必填项（MYSQL_DSN、JWT_SECRET）缺失时进程启动即失败，避免带着错误配置运行。
package config

import (
	"log"
	"os"
	"strconv"

	"github.com/joho/godotenv"
)

// envOr 读取环境变量，没设置或为空时返回默认值。
func envOr(key, def string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return def
}

// envOrInt 读取整型环境变量，解析失败或没设置时返回默认值。
func envOrInt(key string, def int) int {
	if v := os.Getenv(key); v != "" {
		if n, err := strconv.Atoi(v); err == nil {
			return n
		}
	}
	return def
}

// envOrBool 读取布尔环境变量（"true" 为真），没设置时返回默认值。
func envOrBool(key string, def bool) bool {
	if v := os.Getenv(key); v != "" {
		b, err := strconv.ParseBool(v)
		if err == nil {
			return b
		}
	}
	return def
}

// loadDotEnv 尝试加载 .env 文件（godotenv 不会覆盖已经存在的系统环境变量）。
func loadDotEnv() {
	candidates := []string{".env", "../.env", "../../.env"}
	if envFile := os.Getenv("ENV_FILE"); envFile != "" {
		candidates = []string{envFile}
	}
	for _, path := range candidates {
		if _, err := os.Stat(path); err != nil {
			continue
		}
		if err := godotenv.Load(path); err != nil {
			log.Printf("加载环境变量文件 %s 失败: %v", path, err)
		}
		return
	}
}

// 公共常量。
const (
	// RedisUpdateTime 是定时任务把 Redis 计数回写到 MySQL 的时间间隔（单位：秒）。
	RedisUpdateTime = 5
	// MaxConcurrency 预留的最大并发数配置。
	MaxConcurrency = 5000
	// MaxUploadSize 单个上传请求体最大字节数（200MB）。
	MaxUploadSize int64 = 200 << 20
	// MaxMultipartMemory 解析 multipart 表单时内存中最多缓存的字节数（32MB），超出部分落临时文件。
	MaxMultipartMemory int64 = 32 << 20
)

// 运行配置（在 init 中先加载 .env 再从环境变量读取）。
var (
	// 必填项：没有源码默认值。
	MySQLDSN  string // MYSQL_DSN，如 root:pass@tcp(127.0.0.1:3306)/douyin?charset=utf8mb4&parseTime=True&loc=Local
	JWTSecret string // JWT_SECRET，JWT 签名密钥，部署时必须使用随机长密钥

	// Redis
	RedisAddr     string
	RedisPassword string
	RedisDB       int

	// RabbitMQ（事件驱动计数更新）
	RabbitMQURL string

	// 敏感词词库文件（默认相对当前工作目录）
	WordFilterFilePath string

	// 视频上传与存储
	StorageMode    string // local（默认）| qiniu
	UploadDir      string // 本地存储目录
	MediaBaseURL   string // 本地存储对外访问前缀
	VideoWorkers   int    // 视频封面异步处理 worker 数量
	FFmpegPath     string // ffmpeg 可执行文件路径（默认从 PATH 查找）
	QiniuAccessKey string
	QiniuSecretKey string
	QiniuBucket    string
	QiniuDomain    string
	QiniuUseHTTPS  bool
	QiniuZone      string // huabei / huadong / huanan / beimei / xinjiapo

	// 微服务地址（favorite/comment 服务同时用作监听地址）
	BaseServiceAddr     string
	SocialServiceAddr   string
	FavoriteServiceAddr string
	CommentServiceAddr  string

	// HTTP / 调试 / 日志
	APIPort          int
	PprofAddr        string
	LogDir           string
	WSAllowedOrigins string // 允许的 WebSocket Origin，逗号分隔；同源和 localhost 始终允许
)

// init 加载 .env 并读取全部配置，然后校验必填项。
func init() {
	loadDotEnv()

	MySQLDSN = os.Getenv("MYSQL_DSN")
	JWTSecret = os.Getenv("JWT_SECRET")

	RedisAddr = envOr("REDIS_ADDR", "127.0.0.1:6379")
	RedisPassword = envOr("REDIS_PASSWORD", "")
	RedisDB = envOrInt("REDIS_DB", 0)
	RabbitMQURL = envOr("RABBITMQ_URL", "amqp://guest:guest@127.0.0.1:5672/")

	WordFilterFilePath = envOr("WORD_FILTER_FILE", "pub_sms_banned_words.txt")

	StorageMode = envOr("STORAGE_MODE", "local")
	UploadDir = envOr("UPLOAD_DIR", "uploads")
	MediaBaseURL = envOr("MEDIA_BASE_URL", "http://127.0.0.1:8080/media")
	VideoWorkers = envOrInt("VIDEO_WORKERS", 4)
	FFmpegPath = envOr("FFMPEG_PATH", "ffmpeg")

	// 七牛云对象存储配置：默认留空，只有 STORAGE_MODE=qiniu 时才需要配置
	QiniuAccessKey = envOr("QINIU_ACCESS_KEY", "")
	QiniuSecretKey = envOr("QINIU_SECRET_KEY", "")
	QiniuBucket = envOr("QINIU_BUCKET", "")
	QiniuDomain = envOr("QINIU_DOMAIN", "")
	QiniuUseHTTPS = envOrBool("QINIU_USE_HTTPS", false)
	QiniuZone = envOr("QINIU_ZONE", "huabei")

	BaseServiceAddr = envOr("BASE_SERVICE_ADDR", "127.0.0.1:8887")
	SocialServiceAddr = envOr("SOCIAL_SERVICE_ADDR", "127.0.0.1:8886")
	FavoriteServiceAddr = envOr("FAVORITE_SERVICE_ADDR", "127.0.0.1:8881")
	CommentServiceAddr = envOr("COMMENT_SERVICE_ADDR", "127.0.0.1:8882")

	APIPort = envOrInt("API_PORT", 8080)
	PprofAddr = envOr("PPROF_ADDR", "127.0.0.1:6060") // 设为 "off" 可关闭 pprof 服务
	LogDir = envOr("LOG_DIR", "./log")
	WSAllowedOrigins = envOr("WS_ALLOWED_ORIGINS", "")

	if MySQLDSN == "" {
		log.Fatal("缺少必需配置 MYSQL_DSN：请在项目根目录 .env 或环境变量中设置（参考 .env.example）")
	}
	if JWTSecret == "" {
		log.Fatal("缺少必需配置 JWT_SECRET：请在项目根目录 .env 或环境变量中设置（参考 .env.example）")
	}
}
