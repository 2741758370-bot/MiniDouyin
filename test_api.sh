#!/usr/bin/env bash
# 抖音基础版 冒烟测试脚本（Git Bash + curl）
# 用法：先启动 base-service(8887) 和 douyin-api(8080)，然后在项目根目录执行：bash test_api.sh
# 流程：注册新用户 → 登录拿 token → 用 token 查用户详情 → 测两个失败用例

BASE="http://127.0.0.1:8080"
USER="test_$(date +%s)"     # 用时间戳生成唯一用户名，避免重复注册
PASS="DemoPass123"

echo "=========================================="
echo "测试用户: $USER"
echo "=========================================="

echo
echo "== 1. 注册（POST /douyin/user/register/） =="
curl -s -X POST "$BASE/douyin/user/register/?username=$USER&password=$PASS"
echo

echo
echo "== 2. 登录（POST /douyin/user/login/） =="
LOGIN=$(curl -s -X POST "$BASE/douyin/user/login/?username=$USER&password=$PASS")
echo "$LOGIN"

# 从 JSON 里抠出 token 和 user_id（不依赖 jq）
TOKEN=$(echo "$LOGIN" | grep -o '"token":"[^"]*"' | cut -d'"' -f4)
USER_ID=$(echo "$LOGIN" | grep -o '"user_id":[0-9]*' | cut -d':' -f2)
echo
echo "提取到: user_id=$USER_ID  token=${TOKEN:0:24}..."

echo
echo "== 3. 用户详情（GET /douyin/user/，带 token） =="
curl -s "$BASE/douyin/user/?user_id=$USER_ID&token=$TOKEN"
echo

echo
echo "== 4. 登录-密码错误 =="
curl -s -X POST "$BASE/douyin/user/login/?username=$USER&password=wrongpass"
echo

echo
echo "== 5. 用户详情-空 token =="
curl -s "$BASE/douyin/user/?user_id=$USER_ID&token="
echo

echo
echo "== 6. 用户详情-乱填 token（观察是否仍能查到） =="
curl -s "$BASE/douyin/user/?user_id=$USER_ID&token=abc123"
echo
