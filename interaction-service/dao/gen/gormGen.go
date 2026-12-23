// gormGen.go 是 gorm.io/gen 的代码生成器入口（不是服务进程，平时运行服务不需要执行它）。
// 作用：连接 MySQL，读取数据库表结构，按 model 定义生成类型安全的 DAO 代码到 interaction-service/dao 目录。
// 用法：在任意目录执行 go run interaction-service/dao/gen/gormGen.go 均可（输出目录根据源码位置确定）。
package main

import (
	"demotest/common/config"
	"demotest/interaction-service/model"
	"fmt"
	"path/filepath"
	"runtime"

	"gorm.io/driver/mysql"
	"gorm.io/gen"
	"gorm.io/gorm"
)

// MySQLDSN 复用 douyin-api 的公共常量（本地配置已改为 127.0.0.1 douyin 库）。
var MySQLDSN = config.MySQLDSN

func main() {

	// 连接数据库：mysql.Open 返回 GORM 的 MySQL 方言实现，gorm.Open 返回 (*gorm.DB, error)。
	// 连接失败直接 panic（生成器是一次性工具，失败应立刻停止）。
	db, err := gorm.Open(mysql.Open(MySQLDSN))
	if err != nil {
		panic(fmt.Errorf("cannot establish db connection: %w", err))
	}

	// 根据本源码文件位置确定输出目录：interaction-service/dao/gen/gormGen.go 的上一级目录即 interaction-service/dao
	_, thisFile, _, ok := runtime.Caller(0)
	if !ok {
		panic("无法定位生成器源码路径")
	}
	outPath := filepath.Dir(filepath.Dir(thisFile))
	fmt.Println("生成 DAO 到:", outPath)

	// 生成实例：gen.Config 配置生成的输出目录与模式
	//   - OutPath: 生成代码输出目录（固定为 interaction-service/dao，不依赖执行时的工作目录）
	//   - Mode: WithoutContext(不生成带 context 参数的方法) | WithDefaultQuery(生成全局 Q 对象) |
	//           WithQueryInterface(生成查询接口)
	g := gen.NewGenerator(gen.Config{
		OutPath: outPath,
		Mode:    gen.WithoutContext | gen.WithDefaultQuery | gen.WithQueryInterface,
	})
	// 设置目标 db：后续 ApplyBasic 会读取这个库里的表结构（comments、favorites 表）
	g.UseDB(db)

	// 创建模型的方法,生成文件在 dao 目录; 先创建结果不会被后创建的覆盖
	// 会为 Comment、Favorite 两个 model 生成对应的 DAO：comments.gen.go、favorites.gen.go、gen.go
	g.ApplyBasic(model.Comment{}, model.Favorite{})

	// 执行生成：写出文件到 OutPath
	g.Execute()
}
