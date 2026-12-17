set -eu

# 日常登录间隔 8 至 20 秒，每 15 分钟穿插一次异常场景。
next=0
while true; do
    now=$(date +%s)
    if [ "$now" -ge "$next" ]; then
        sh /login.sh test > /dev/null
        next=$((now + 900))
    fi
    sh /login.sh normal > /dev/null
    sleep $((8 + $(date +%s%N) % 13))
done
