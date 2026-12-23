package handler

import (
	"context"
	"crypto/sha512"
	"demotest/base-service/global"
	"demotest/base-service/model"
	pb "demotest/base-service/proto"
	"demotest/common/config"
	"demotest/common/errcode"
	util "demotest/common/redisutil"
	"errors"
	"fmt"
	"github.com/dgrijalva/jwt-go"
	gomysql "github.com/go-sql-driver/mysql"
	"go.uber.org/zap"
	"gorm.io/gorm"
	"math/rand"
	"strconv"
	"strings"
	"time"

	"github.com/anaskhan96/go-password-encoder"
)

// isDuplicateKeyErr 判断是否 MySQL 唯一键冲突错误（错误码 1062 Duplicate entry）。
func isDuplicateKeyErr(err error) bool {
	var mysqlErr *gomysql.MySQLError
	return errors.As(err, &mysqlErr) && mysqlErr.Number == 1062
}

type UserServe struct {
	pb.UnimplementedUserServiceServer
}

/*
	要实现三个接口的实例
	UserRegister(context.Context, *RegisterReq) (*RegisterOrLoginInfoResp, error)
	UserLogin(context.Context, *LoginReq) (*RegisterOrLoginInfoResp, error)
	UserDetail(context.Context, *DetailRep) (*UserDetailResp,	 error)
*/
//密码加密的函数
func EncodingPassword(oldpassword string) string {

	options := &password.Options{16, 100, 32, sha512.New}
	salt, encodedPwd := password.Encode(oldpassword, options)
	newpassword := fmt.Sprintf("$pbkdf2-sha512$%s$%s", salt, encodedPwd)
	return newpassword
}

/*
1.实现用户注册的接口，注册的时候会自动登录所以也要存token
*/
func (s *UserServe) UserRegister(ctx context.Context, req *pb.RegisterReq) (*pb.RegisterOrLoginInfoResp, error) {
	//取出信息
	username := strings.TrimSpace(req.Username)
	password := req.Password
	// 服务层最终校验：用户名（去首尾空格后）和密码都不能为空
	if username == "" || password == "" {
		return &pb.RegisterOrLoginInfoResp{
			StatusCode: errcode.BadRequest,
			StatusMsg:  "用户名和密码不能为空",
		}, nil
	}
	//加密后的密码
	newpassword := EncodingPassword(password)
	//查询用户名是否存在
	var user model.User
	result := global.DB.Table("user").Where("name = ?", username).First(&user)
	if result.Error != nil {
		if errors.Is(result.Error, gorm.ErrRecordNotFound) {
			/* 用户名不存在,就把用户添加进去
			添加一条记录
			生成token
			*/
			// 头像地址列表
			avatarURLs := []string{
				"https://th.bing.com/th?id=OIP.sYQ-V3EviYCtpoSDBEuj4gAAAA&w=250&h=250&c=8&rs=1&qlt=90&o=6&dpr=1.5&pid=3.1&rm=2",
				"https://th.bing.com/th?id=OIP.VGCWVwVU92WcwhgZCbJNhAAAAA&w=250&h=250&c=8&rs=1&qlt=90&o=6&dpr=1.5&pid=3.1&rm=2",
				"https://th.bing.com/th?id=OIP.ZtrvDWpDrJNiyRQj6DwPvwAAAA&w=250&h=250&c=8&rs=1&qlt=90&o=6&dpr=1.5&pid=3.1&rm=2",
				"https://th.bing.com/th?id=OIP.NfRGPXQCHEqoRQsBRqqHngAAAA&w=250&h=250&c=8&rs=1&qlt=90&o=6&dpr=1.5&pid=3.1&rm=2",
				"https://th.bing.com/th/id/OIP.hY5BzKbBo4xGW8XGUi9EagAAAA?w=180&h=180&c=7&r=0&o=5&dpr=1.5&pid=1.7",
				"https://th.bing.com/th/id/OIP.LYRZ_nETF4W4VchbeGIP5gAAAA?w=210&h=209&c=7&r=0&o=5&dpr=1.5&pid=1.7",
				"https://th.bing.com/th/id/OIP.jPmwChP95v4N0kaBQJuAQQAAAA?w=209&h=209&c=7&r=0&o=5&dpr=1.5&pid=1.7",
				// 添加更多头像地址
			}

			// 背景地址列表
			backgroundURLs := []string{
				"https://pic1.zhimg.com/80/v2-73b8307b2db44c617f4e8515ce67dd39_1440w.webp?source=1940ef5c",
				"https://picx.zhimg.com/80/v2-e5427c1e9ad8aaad99d643e7bd7e927b_1440w.webp?source=1940ef5c",
				"https://picx.zhimg.com/80/v2-d024c6ad6851b266e8509d1aa0948ceb_1440w.webp?source=1940ef5c",
				"https://picx.zhimg.com/80/v2-904505bcf0c424788f6028b8952aa2e7_1440w.webp?source=1940ef5c",
				"https://pica.zhimg.com/80/v2-6665ba00a7f4bf46cf76d9169be1c9e1_1440w.webp?source=1940ef5c",
				// 添加更多背景地址
			}

			// 签名列表
			signatureList := []string{
				"抖音走出中国面向世界",
				"姐抽的是烟，它伤肺。但不伤心",
				"你若折断她半边翅膀，我便毁了你整个天堂",
				"你的酒窝没有酒，我却醉得像条狗",
				"心里有座坟，埋着未亡人",
				// 添加更多签名
			}

			// 生成随机索引（Go 1.20+ 全局 math/rand 自动随机播种，无需手动 rand.Seed）
			avatarIndex := rand.Intn(len(avatarURLs))
			backgroundIndex := rand.Intn(len(backgroundURLs))
			signatureIndex := rand.Intn(len(signatureList))

			// 获取对应的地址和签名
			avatarURL := avatarURLs[avatarIndex]
			backgroundURL := backgroundURLs[backgroundIndex]
			signature := signatureList[signatureIndex]
			user := model.User{
				Id:              0,
				Name:            username,
				Password:        newpassword,
				Avatar:          avatarURL,
				BackgroundImage: backgroundURL,
				Signature:       signature,
			}
			result := global.DB.Table("user").Create(&user) // 通过数据的指针来创建
			if result.Error != nil {
				if isDuplicateKeyErr(result.Error) {
					// 并发注册同一用户名时，唯一索引会拦下后到的插入
					return &pb.RegisterOrLoginInfoResp{
						StatusCode: errcode.BadRequest,
						StatusMsg:  "用户名已经存在",
					}, nil
				}
				zap.S().Errorw("创建用户失败", "username", username, "err", result.Error)
				return &pb.RegisterOrLoginInfoResp{
					StatusCode: errcode.InternalError,
					StatusMsg:  "注册失败：创建用户失败，请稍后重试",
				}, nil
			}

			// 创建成功后根据 id 生成 token
			token := jwt.New(jwt.SigningMethodHS256)
			claims := token.Claims.(jwt.MapClaims)
			claims["sub"] = user.Id
			claims["name"] = username
			claims["iat"] = time.Now().Unix()
			claims["exp"] = time.Now().Add(time.Hour * 24 * 30).Unix()

			key := []byte(config.JWTSecret)
			tokenString, err := token.SignedString(key)
			if err != nil {
				zap.S().Errorw("生成 JWT 失败", "err", err)
				return &pb.RegisterOrLoginInfoResp{
					StatusCode: errcode.InternalError,
					StatusMsg:  "注册失败：生成登录凭证失败，请稍后重试",
				}, nil
			}
			if err := global.RS.Set(tokenString, strconv.Itoa(int(user.Id)), 30*24*time.Hour).Err(); err != nil {
				zap.S().Errorw("保存登录 token 到 Redis 失败", "err", err)
				return &pb.RegisterOrLoginInfoResp{
					StatusCode: errcode.InternalError,
					StatusMsg:  "注册失败：保存登录状态失败，请稍后重试",
				}, nil
			}

			return &pb.RegisterOrLoginInfoResp{
				StatusCode: errcode.Success,
				StatusMsg:  "注册成功",
				UserId:     user.Id,
				Token:      tokenString,
			}, nil
		}

		// 查询用户名时发生非 NotFound 的数据库错误
		zap.S().Errorw("查询用户失败", "username", username, "err", result.Error)
		return &pb.RegisterOrLoginInfoResp{
			StatusCode: errcode.InternalError,
			StatusMsg:  "注册失败：查询用户异常，请稍后重试",
		}, nil
	}

	// 用户名已存在
	return &pb.RegisterOrLoginInfoResp{
		StatusCode: errcode.BadRequest,
		StatusMsg:  "用户名已经存在",
		UserId:     0,
		Token:      "",
	}, nil
}

/*
2.实现用户登录的接口
*/
func (s *UserServe) UserLogin(ctx context.Context, req *pb.LoginReq) (*pb.RegisterOrLoginInfoResp, error) {
	/*
		1.先通过用户名查询加密后的密码
		2.然后利用函数解密
		3.通过传来的密码进行比对
	*/
	username := req.Username
	oldpassword := req.Password
	var user model.User
	result := global.DB.Table("user").Where("name = ?", username).First(&user)
	if result.Error != nil {
		if errors.Is(result.Error, gorm.ErrRecordNotFound) {
			zap.S().Error("用户尚未注册")
			return &pb.RegisterOrLoginInfoResp{
				StatusCode: errcode.BadRequest,
				StatusMsg:  "用户尚未注册",
				UserId:     0,
				Token:      "",
			}, nil
		}
		zap.S().Errorw("查询用户失败", "username", username, "err", result.Error)
		return &pb.RegisterOrLoginInfoResp{
			StatusCode: errcode.InternalError,
			StatusMsg:  "登录失败：查询用户失败，请稍后重试",
			UserId:     0,
			Token:      "",
		}, nil
	}
	options := &password.Options{16, 100, 32, sha512.New}
	passwordInfo := strings.Split(user.Password, "$")
	// 正常格式为 $pbkdf2-sha512$<salt>$<hash>，长度必须为 4 且算法标识匹配
	if len(passwordInfo) != 4 || passwordInfo[1] != "pbkdf2-sha512" {
		zap.S().Errorw("用户密码格式异常", "userId", user.Id)
		return &pb.RegisterOrLoginInfoResp{
			StatusCode: errcode.InternalError,
			StatusMsg:  "登录失败，请稍后重试",
		}, nil
	}
	check := password.Verify(oldpassword, passwordInfo[2], passwordInfo[3], options)
	if check {
		//将token存入到redis中，并且返回到前端
		// 创建一个新的 JWT
		token := jwt.New(jwt.SigningMethodHS256)
		// 设置 JWT 的声明（Payload）
		claims := token.Claims.(jwt.MapClaims)
		claims["sub"] = user.Id                               // 主题
		claims["name"] = username                             // 名称
		claims["iat"] = time.Now().Unix()                     // 签发时间
		claims["exp"] = time.Now().Add(time.Hour * 24).Unix() // 过期时间

		// 设置密钥（统一从配置读取，部署时通过 JWT_SECRET 环境变量覆盖）
		key := []byte(config.JWTSecret)

		// 签名并获取完整的 JWT 字符串
		tokenString, err := token.SignedString(key)
		if err != nil {
			zap.S().Errorw("生成 JWT 失败", "err", err)
			return &pb.RegisterOrLoginInfoResp{
				StatusCode: errcode.InternalError,
				StatusMsg:  "登录失败：生成登录凭证失败，请稍后重试",
			}, nil
		}

		if err := global.RS.Set(tokenString, strconv.Itoa(int(user.Id)), 24*time.Hour).Err(); err != nil {
			zap.S().Errorw("保存登录 token 到 Redis 失败", "err", err)
			return &pb.RegisterOrLoginInfoResp{
				StatusCode: errcode.InternalError,
				StatusMsg:  "登录失败：保存登录状态失败，请稍后重试",
			}, nil
		}
		zap.S().Info("登录成功")
		resp := &pb.RegisterOrLoginInfoResp{
			StatusCode: errcode.Success,
			StatusMsg:  "登录成功",
			UserId:     user.Id,
			Token:      tokenString,
		}
		return resp, nil
	} else {
		zap.S().Error("密码不正确")
		resp := &pb.RegisterOrLoginInfoResp{
			StatusCode: errcode.BadRequest,
			StatusMsg:  "请检查用户名或者密码",
			UserId:     0,
			Token:      "",
		}
		return resp, nil
	}

}

/*
3.实现查询用户详情的接口
*/
func (s *UserServe) UserDetail(ctx context.Context, req *pb.DetailRep) (*pb.UserDetailResp, error) {
	// 校验 token：必须能在 Redis 查到有效的 uid（不只是非空）
	uidStr, err := global.RS.Get(req.Token).Result()
	if err != nil || uidStr == "" {
		return &pb.UserDetailResp{
			StatusCode: errcode.Unauthorized,
			StatusMsg:  "登录已过期，请重新登录",
		}, nil
	}
	Intuid, err := strconv.ParseInt(uidStr, 10, 64)
	if err != nil || Intuid <= 0 {
		return &pb.UserDetailResp{
			StatusCode: errcode.Unauthorized,
			StatusMsg:  "登录已过期，请重新登录",
		}, nil
	}

	targetID, err := strconv.ParseInt(req.UserId, 10, 64)
	if err != nil || targetID <= 0 {
		return &pb.UserDetailResp{
			StatusCode: errcode.BadRequest,
			StatusMsg:  "user_id 参数错误",
		}, nil
	}

	var user model.User
	result := global.DB.Table("user").Where("id = ?", targetID).First(&user)
	if result.Error != nil {
		if errors.Is(result.Error, gorm.ErrRecordNotFound) {
			return &pb.UserDetailResp{
				StatusCode: errcode.NotFound,
				StatusMsg:  "用户不存在",
			}, nil
		}
		zap.S().Errorw("查询目标用户失败", "userId", targetID, "err", result.Error)
		return &pb.UserDetailResp{
			StatusCode: errcode.InternalError,
			StatusMsg:  "查询用户失败，请稍后重试",
		}, nil
	}

	var Isfollow bool
	var attentions []model.Attention
	if err := global.DB.Table("attention").
		Where("user_id = ? AND to_user_id = ?", Intuid, targetID).
		Find(&attentions).Error; err != nil {
		zap.S().Errorw("查询关注关系失败", "viewerId", Intuid, "targetId", targetID, "err", err)
		return &pb.UserDetailResp{
			StatusCode: errcode.InternalError,
			StatusMsg:  "查询用户失败，请稍后重试",
		}, nil
	}
	if len(attentions) > 0 {
		Isfollow = true
	}

	// 查询目标用户的 4 项计数（Redis 中按目标用户 id 缓存）
	TotalFavorited, FavoriteCount, FollowerCount, FollowCount, err := util.GetUserAllUserData(user.Id)
	if err != nil {
		zap.S().Errorw("读取用户计数失败", "userId", user.Id, "err", err)
		// 计数读取失败不影响资料返回，计数保持 0
	}
	pbUser := &pb.User{
		Id:            user.Id,
		Name:          user.Name,
		FollowCount:   FollowCount,
		FollowerCount: FollowerCount,
		//TODO 需要另外进行查询
		IsFollow:        Isfollow,
		Avatar:          user.Avatar,
		BackgroundImage: user.BackgroundImage,
		Signature:       user.Signature,
		TotalFavorited:  TotalFavorited,
		WorkCount:       user.WorkCount,
		FavoriteCount:   FavoriteCount,
	}
	return &pb.UserDetailResp{
		StatusCode: errcode.Success,
		StatusMsg:  "成功",
		User:       pbUser,
	}, nil
}
