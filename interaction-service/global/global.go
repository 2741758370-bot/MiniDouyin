// Package global 提供 interaction-service 进程内共享的全局对象（MySQL/Redis 连接、日志器等）。
//
// 语法点：包级变量在包被导入时先声明为零值，随后 Go 自动执行 init() 完成初始化；
// 这个 init() 会在 main() 第一行之前运行（因为 main 所在包的 import 链里 import 了本包）。
package global

import (
	"demotest/common/config"
	"demotest/common/redisutil"
	"github.com/go-redis/redis"
	"gorm.io/driver/mysql"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
	"log"
	"os"
	"time"
)

var (
	DB *gorm.DB // MySQL 数据库连接（GORM）
)
var (
	RS *redis.Client // Redis 客户端
)

// init 在包被导入时自动执行一次（早于 main）：
// 1) 用 douyin-api 公共常量里的 MySQL_DSN 连 MySQL，结果存入 global.DB；
// 2) 用 config.RedisAddr/RedisPassword/RedisDB 创建 Redis 客户端存入 global.RS。
//
// 注意：
//   - 连接信息由公共配置包 common/config 统一提供（环境变量/.env 驱动）。
func init() {
	/*
		mysql的全局连接
	*/
	dsn := config.MySQLDSN
	// GORM 的 SQL 日志器：打印每条 SQL，慢查询阈值 1 秒，忽略 ErrRecordNotFound
	newLogger := logger.New(
		log.New(os.Stdout, "\r\n", log.LstdFlags), // io writer
		logger.Config{
			SlowThreshold:             time.Second, // Slow SQL threshold
			LogLevel:                  logger.Info, // Log level
			IgnoreRecordNotFoundError: true,        // Ignore ErrRecordNotFound error for log
			ParameterizedQueries:      true,        // Don't include params in the SQL log
			Colorful:                  true,        // Disable color
		},
	)
	// gorm.Open 返回 (*gorm.DB, error)；必须检查，数据库连不上时启动即失败
	var err error
	DB, err = gorm.Open(mysql.Open(dsn), &gorm.Config{
		Logger: newLogger,
	})
	if err != nil {
		log.Fatalf("interaction-service 连接 MySQL 失败: %v", err)
	}
	/*
		redis的全局连接
	*/
	// redis.NewClient 只是创建客户端（惰性连接），这里 Ping 一次确认 Redis 可用
	RS = redis.NewClient(&redis.Options{
		Addr:     config.RedisAddr,     // Redis 服务器地址和端口
		Password: config.RedisPassword, // Redis 服务器密码，如果没有设置密码则为空字符串
		DB:       config.RedisDB,       // Redis 数据库索引，默认为 0
	})
	if err := RS.Ping().Err(); err != nil {
		log.Fatalf("interaction-service 连接 Redis 失败: %v", err)
	}
	redisutil.Init(RS, DB)
}
