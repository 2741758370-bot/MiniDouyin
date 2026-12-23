package model

// Favorite 点赞表（对应 MySQL 的 favorites 表）：一行 = 某个用户点赞了某个视频。
//
// 字段映射：
//
//	UserId     -> user_id     点赞的用户 id
//	VideoId    -> video_id    被点赞的视频 id
//	CreateTime -> create_time 点赞时间（Unix 毫秒级时间戳，创建时手动写入 time.Now().UnixMilli()）
//
// 注意：结构体里没有主键字段标签（表里是 (user_id, video_id) 联合主键），
// 所以 GORM 不会把自增/主键值回填回来；这里也不需要回填。
type Favorite struct {
	UserId     int64 `gorm:"column:user_id;primaryKey"`
	VideoId    int64 `gorm:"column:video_id;primaryKey"`
	CreateTime int64 `gorm:"column:create_time;not null"`
}
