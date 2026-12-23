// Package global 保存 douyin-api 进程内的“全局变量”（数据库连接、Redis 客户端等），
// 其他包通过 import 这个包直接使用 global.DB / global.RS 等。
package global

import (
	"demotest/common/config"
	"demotest/common/redisutil"
	"log"
	"os"
	"time"

	"github.com/go-redis/redis"
	"gorm.io/driver/mysql"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
)

// 包级变量：整个 douyin-api 进程共享。
var (
	DB *gorm.DB      // MySQL 数据库连接（GORM 封装）
	RS *redis.Client // Redis 客户端
)

// init 在包被导入时自动执行（早于 main）：建立 MySQL/Redis 客户端。
func init() {
	newLogger := logger.New(
		log.New(os.Stdout, "\r\n", log.LstdFlags),
		logger.Config{
			SlowThreshold:             time.Second,
			LogLevel:                  logger.Info,
			IgnoreRecordNotFoundError: true,
			ParameterizedQueries:      true,
			Colorful:                  true,
		},
	)

	var err error
	DB, err = gorm.Open(mysql.Open(config.MySQLDSN), &gorm.Config{
		Logger: newLogger,
	})
	if err != nil {
		log.Fatalf("连接 MySQL 失败: %v", err)
	}

	RS = redis.NewClient(&redis.Options{
		Addr:     config.RedisAddr,
		Password: config.RedisPassword,
		DB:       config.RedisDB,
	})
	if err := RS.Ping().Err(); err != nil {
		log.Fatalf("连接 Redis 失败: %v", err)
	}
	redisutil.Init(RS, DB)
}
