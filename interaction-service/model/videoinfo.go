package model

// Video 查询载体结构体：对应 MySQL 的 videos 表，用来承接查询结果（例如 handler/favorite.go 里的 GetVideo/GetVideos）。
//
// 语法点：
//   - UserID 上的 `gorm:"foreignKey:UserID"` 声明 User 关联通过 UserID 外键；
//     但本项目大多数地方是分开查询（先查 videos 再查 user），并不会自动加载 User。
//   - IsFavorite 不是数据库表的列，是查询/计算后用来表示“当前用户是否点过赞”的字段。
type Video struct {
	VideoID       int64
	UserID        int64 `gorm:"foreignKey:UserID"`
	User          User  `gorm:"-"`
	PlayURL       string
	CoverURL      string
	FavoriteCount int64
	CommentCount  int64
	IsFavorite    bool `gorm:"-"`
	Title         string
}

// User 查询载体结构体：对应 MySQL 的 user 表（不含 Password，避免把密码哈希带进业务数据）。
type User struct {
	ID              int64
	Name            string
	FollowCount     int64
	FollowerCount   int64
	IsFollow        bool `gorm:"-"`
	Avatar          string
	BackgroundImage string
	Signature       string
	TotalFavorited  int64
	WorkCount       int64
	FavoriteCount   int64
}
