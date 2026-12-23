// Package global 存放 social-service 进程内的全局对象（MySQL、Redis 等连接）。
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

// 定义全局变量
var (
	DB *gorm.DB      // mysql 数据库连接（GORM）
	RS *redis.Client // redis 客户端
)

// init 在包加载时自动执行一次：创建 MySQL/Redis 客户端，连接失败则启动失败。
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
		log.Fatalf("social-service 连接 MySQL 失败: %v", err)
	}

	RS = redis.NewClient(&redis.Options{
		Addr:     config.RedisAddr,
		Password: config.RedisPassword,
		DB:       config.RedisDB,
	})
	if err := RS.Ping().Err(); err != nil {
		log.Fatalf("social-service 连接 Redis 失败: %v", err)
	}
	redisutil.Init(RS, DB)
}
