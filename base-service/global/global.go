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

var (
	DB *gorm.DB
)
var (
	RS *redis.Client
)

func init() {
	/*
		mysql的全局连接
	*/
	newLogger := logger.New(
		log.New(os.Stdout, "\r\n", log.LstdFlags), // io writer
		logger.Config{
			SlowThreshold:             time.Second, // Slow SQL threshold
			LogLevel:                  logger.Info, // Log level
			IgnoreRecordNotFoundError: true,        // Ignore ErrRecordNotFound error for logger
			ParameterizedQueries:      true,        // Don't include params in the SQL log
			Colorful:                  true,        // Disable color
		},
	)
	var err error
	DB, err = gorm.Open(mysql.Open(config.MySQLDSN), &gorm.Config{
		Logger: newLogger,
	})
	if err != nil {
		log.Fatalf("连接 MySQL 失败: %v", err)
	}
	/*
		redis的全局连接
	*/
	RS = redis.NewClient(&redis.Options{
		Addr:     config.RedisAddr,     // Redis 服务器地址和端口
		Password: config.RedisPassword, // Redis 密码（本地为空）
		DB:       config.RedisDB,       // Redis 数据库索引
	})
	if err := RS.Ping().Err(); err != nil {
		log.Fatalf("连接 Redis 失败: %v", err)
	}
	redisutil.Init(RS, DB)
}
