package model

// Video 对应视频表 videos。Author / IsFavorite 不是数据库列，查询后由业务代码填充或计算。
type Video struct {
	VideoID       int64 `gorm:"primaryKey;autoIncrement;column:video_id"`
	UserID        int64
	Author        User `gorm:"-"`
	PlayURL       string
	CoverURL      string
	FavoriteCount int64
	CommentCount  int64
	IsFavorite    bool `gorm:"-"`
	Title         string
	CreatedTime   int64 // 毫秒级 Unix 时间戳，对应 BIGINT created_time
	Status        int8  // 0=封面处理中 1=就绪 2=处理失败
}
