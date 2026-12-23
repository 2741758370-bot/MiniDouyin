package global

import (
	"demotest/common/config"
	"os"
	"path/filepath"

	"github.com/natefinch/lumberjack"
	"go.uber.org/zap"
	"go.uber.org/zap/zapcore"
)

// 三个全局日志器：
//   - InfoLogger：写入 info 文件（级别 >= Info）
//   - ErrLogger：写入 error 文件（级别 >= Error）
//   - ConsoleLogger：输出到控制台（开发环境用）
var InfoLogger *zap.Logger
var ErrLogger *zap.Logger
var ConsoleLogger *zap.Logger

// init 在包导入时自动执行：初始化日志器并打一条启动日志。
func init() {
	InitLogger()
	ConsoleLogger.Info("日志服务启动")
}

// SyncLoggers 在服务优雅退出时刷新日志缓冲（由各服务入口在退出前调用）。
func SyncLoggers() {
	if InfoLogger != nil {
		_ = InfoLogger.Sync()
	}
	if ErrLogger != nil {
		_ = ErrLogger.Sync()
	}
	if ConsoleLogger != nil {
		_ = ConsoleLogger.Sync()
	}
}

// InitLogger 创建 InfoLogger / ErrLogger / ConsoleLogger。
func InitLogger() {
	infoWriteSyncer := getLogWriter("info")
	errWriteSyncer := getLogWriter("error")
	encoder := getEncoder()
	infoCore := zapcore.NewCore(encoder, infoWriteSyncer, zapcore.InfoLevel)
	errCore := zapcore.NewCore(encoder, errWriteSyncer, zapcore.ErrorLevel)

	InfoLogger = zap.New(infoCore, zap.AddCaller())
	ErrLogger = zap.New(errCore, zap.AddCaller())

	logger, err := zap.NewDevelopment() // 控制台开发日志
	if err != nil {
		panic(err)
	}
	ConsoleLogger = logger
}

func getEncoder() zapcore.Encoder {
	encoderConfig := zap.NewProductionEncoderConfig()
	encoderConfig.EncodeTime = zapcore.ISO8601TimeEncoder
	encoderConfig.EncodeLevel = zapcore.CapitalLevelEncoder
	return zapcore.NewJSONEncoder(encoderConfig)
}

// getLogWriter 返回带日志切割的 WriteSyncer；日志根目录来自公共配置 config.LogDir（默认 ./log）。
func getLogWriter(infoOrErr string) zapcore.WriteSyncer {
	logDir := filepath.Join(config.LogDir, infoOrErr)
	if err := os.MkdirAll(logDir, 0o755); err != nil {
		// 目录创建失败时仍交给 lumberjack 尝试打开文件，并在首次写入时报错
		zap.L().Warn("创建日志目录失败", zap.String("dir", logDir), zap.Error(err))
	}
	filename := filepath.Join(logDir, infoOrErr+".log")
	lumberJackLogger := &lumberjack.Logger{
		Filename:   filename,
		MaxSize:    10, // 每个文件 10MB 轮转
		MaxBackups: 10,
		MaxAge:     30,
		Compress:   false,
		LocalTime:  true,
	}
	return zapcore.AddSync(lumberJackLogger)
}
