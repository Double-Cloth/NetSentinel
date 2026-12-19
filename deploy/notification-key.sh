#!/bin/sh
set -eu
key=$(openssl rand -base64 32)
printf 'NETSENTINEL_NOTIFICATION_KEY=%s\n' "$key"
