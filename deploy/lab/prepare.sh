set -eu

# 主机与采集端分别持有自己的私钥，重启时沿用原有身份。
for key in /keys/host /sources/client; do
    if [ ! -f "$key" ]; then
        ssh-keygen -q -t ed25519 -N '' -f "$key"
    fi
done
install -m 644 /keys/host.pub /sources/host.pub
install -m 644 /sources/client.pub /keys/client.pub
chown 10001:10001 /sources/client
chmod 600 /sources/client

if [ ! -f /export/generation ]; then
    cat /proc/sys/kernel/random/uuid > /export/generation
fi
touch /export/ssh.log
cat > /sources/sources.json <<'EOF'
[{
  "ref": "lab-ssh",
  "label": "独立登录测试主机",
  "address": "172.30.139.10:2222",
  "user": "fixture",
  "log_path": "/export/ssh.log",
  "generation_path": "/export/generation",
  "host_key_file": "host.pub",
  "private_key_file": "client"
}]
EOF
