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
            login "$user" "$password"
            ;;
        test|R-001|R-003|R-004|R-005)
            # 每次单独分组，避免上一轮仍处于阈值以上。
            ip="2001:db8:$(printf '%x:%x:%x' "$((seed / 4294967296 % 65536))" "$((seed / 65536 % 65536))" "$((seed % 65536))")::1"
            if [ "$1" = test ] || [ "$1" = R-001 ] || [ "$1" = R-003 ]; then
                user="ops$seed"
                for attempt in 1 2 3 4 5; do
                    login "$user" incorrect
                done
                if [ "$1" != R-001 ]; then login "$user" "$password"; fi
            fi
            if [ "$1" = R-004 ]; then
                for n in 1 2 3 4 5; do login "staff$n" incorrect; done
            elif [ "$1" = test ] || [ "$1" = R-005 ]; then
                ip="${ip%1}2"
                for n in 1 2 3 4 5 6 7 8 9 10; do
                    login "invalid user guest$n" incorrect
                done
            fi
            ;;
        *) echo '用法：sh /login.sh [test|normal|R-001|R-003|R-004|R-005]' >&2; return 2 ;;
    esac
}

scenario=$(generate "${1:-test}")
printf '%s\n' "$scenario" >&9
printf '%s\n' "$scenario"
