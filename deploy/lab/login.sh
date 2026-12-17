set -eu

# 仅在容器内进行模拟校验，不访问系统账号或网络。
cd /srv/fixture/export
exec 9>>ssh.log
flock 9
timestamp=$(date -u +%Y-%m-%dT%H:%M:%S.%6NZ)
seed=$(date +%s%N)
password=$(cat /proc/sys/kernel/random/uuid)
port=$((40000 + seed % 20000))

login() {
    if [ "$2" = "$password" ]; then
        result=Accepted
    else
        result=Failed
    fi
    port=$((port + 1))
    printf '%s lab-ssh sshd[%s]: %s password for %s from %s port %s ssh2\n' \
        "$timestamp" "$$" "$result" "$1" "$ip" "$port"
}

generate() {
    case "$1" in
        normal)
            ip="192.0.2.$((seed % 12 + 1))"
            case $((seed % 4)) in
                0) user=backup ;;
                1) user=deploy ;;
                2) user=ops ;;
                3) user=monitor ;;
            esac
            if [ $((seed % 17)) -eq 0 ]; then
                login "$user" incorrect
            fi
            login "$user" "$password"
            ;;
        test)
            # 每次单独分组，避免上一轮仍处于阈值以上。
            ip="198.51.100.$((seed % 254 + 1))"
            user="ops$seed"
            for attempt in 1 2 3 4 5; do
                login "$user" incorrect
            done
            login "$user" "$password"
            ip="2001:db8:$(printf '%x:%x' "$((seed / 65536 % 65536))" "$((seed % 65536))")::1"
            for n in 1 2 3 4 5 6 7 8 9 10; do
                login "invalid user guest$n" incorrect
            done
            ;;
        *) echo '用法：sh /login.sh [test|normal]' >&2; return 2 ;;
    esac
}

scenario=$(generate "${1:-test}")
printf '%s\n' "$scenario" >&9
printf '%s\n' "$scenario"
