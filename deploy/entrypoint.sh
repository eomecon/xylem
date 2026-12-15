#!/bin/sh
# Xylem Gateway 容器入口：启动即校验，不满足就退出。
#
# 这里做两件以前被“容错”掉的事：
#   1. 挂载目录的属主必须等于 HOST_UID。以前失败的是
#      `chown … || true`，容器照样起来，然后在 ~/.xylem 留下一堆
#      别人 uid 的文件，CLI 报 permission denied。
#   2. 容器内 `xylem version` 必须等于构建时写进镜像的版本
#      （XYLEM_VERSION）。版本说不清的容器不允许对外服务。
#
# 端口归属（占用者的 compose project）只能由宿主侧的 make deploy 检查，
# 容器看不到宿主进程表。
set -eu

DATA_DIR=/home/xylem/.xylem

: "${HOST_UID:?set HOST_UID (see deploy/env/prod.env)}"
: "${XYLEM_VERSION:?set XYLEM_VERSION (use make deploy, see deploy/env/prod.env)}"

if [ ! -d "$DATA_DIR" ]; then
	echo "entrypoint: data directory $DATA_DIR is not mounted (XYLEM_HOME)" >&2
	exit 1
fi

owner="$(stat -c '%u' "$DATA_DIR")"
if [ "$owner" != "$HOST_UID" ]; then
	echo "entrypoint: refusing to start: data directory $DATA_DIR is owned by uid $owner, expected HOST_UID=$HOST_UID" >&2
	echo "entrypoint: fix with: sudo chown -R $HOST_UID:$HOST_UID <host data dir> (this container must not chown it)" >&2
	exit 1
fi

have="$(xylem version | awk '{print $2}')"
if [ "$have" != "$XYLEM_VERSION" ]; then
	echo "entrypoint: refusing to start: container binary reports version '$have', image was stamped '$XYLEM_VERSION'" >&2
	exit 1
fi

exec "$@"
