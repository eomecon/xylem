#!/usr/bin/env bash
# 唯一的正式/验证部署入口：读 deploy/env/<env>.env → build → tag → up →
# 等 /health → 跑三条铁律 → 成功记 .last-good，失败用 .last-good 回滚。
#
# 用法：
#   ./scripts/deploy.sh [env-file]        # 默认 deploy/env/prod.env
#   ENV_FILE=deploy/env/dev.env ./scripts/deploy.sh
#   FRESH=1 ./scripts/deploy.sh           # 首次安装：失败时不回滚（路径不变）
#   SKIP_BUILD=1 ./scripts/deploy.sh      # 不构建，直接 up 现有 tag（排障用）
#
# 与 compose 的分工：compose 负责“缺变量就拒绝渲染 + 记录 version/sha 标签”，
# 这里负责构建、健康等待、三条铁律与回滚。默认值只有 deploy/env/*.env 一处。
#
# 注意：compose 的 --env-file 优先于 shell 环境变量，所以本次部署算出的
# version/sha（以及回滚时的 image/version）要写进一份临时 env 文件，
# 后写的键覆盖前写的。

set -euo pipefail

ENV_FILE="${1:-${ENV_FILE:-deploy/env/prod.env}}"
FRESH="${FRESH:-0}"
SKIP_BUILD="${SKIP_BUILD:-0}"

die() { echo "deploy: $*" >&2; exit 1; }
say() { echo "==> $*"; }

[ -f "$ENV_FILE" ] || die "env file not found: $ENV_FILE"
# 先清掉可能从外层环境漏进来的同名变量：compose 里 shell 环境优先于
# --env-file，留着会让“清单之外”的值悄悄生效。清单是唯一来源。
unset HOST_UID HOST_GID XYLEM_PORT XYLEM_HOME XYLEM_IMAGE \
	XYLEM_VERSION XYLEM_GIT_SHA COMPOSE_PROJECT_NAME 2>/dev/null || true
# shellcheck disable=SC1090
. "$ENV_FILE"

for v in HOST_UID HOST_GID XYLEM_PORT XYLEM_HOME XYLEM_IMAGE COMPOSE_PROJECT_NAME; do
	[ -n "${!v:-}" ] || die "$v is empty in $ENV_FILE (this file is the only source of defaults)"
done

PORT="$XYLEM_PORT"
PROJECT="$COMPOSE_PROJECT_NAME"
REPO="${XYLEM_IMAGE%:*}"
DATA="$XYLEM_HOME"
LASTGOOD="$DATA/.last-good"

# 生效的 env 文件：清单 + 本次算出的部署身份（后写的覆盖前写的）
WORK_ENV="$(mktemp -t xylem-deploy-env.XXXXXX)"
trap 'rm -f "$WORK_ENV"' EXIT
cat "$ENV_FILE" >"$WORK_ENV"

git rev-parse --git-dir >/dev/null 2>&1 || die "not a git checkout: cannot stamp version/sha"
VERSION="$(git describe --tags --always --dirty 2>/dev/null | sed -e 's/^v//' -e 's/-g[0-9a-f]*$//')"
SHA="$(git rev-parse --short HEAD)"
if [ -n "$(git status --porcelain)" ]; then
	SHA="$SHA-dirty"
fi
{
	echo "XYLEM_VERSION=$VERSION"
	echo "XYLEM_GIT_SHA=$SHA"
} >>"$WORK_ENV"
VERSION_TAG="$REPO:$VERSION"
COMPOSE=(docker compose --env-file "$WORK_ENV" -f docker-compose.yml)

say "env=$ENV_FILE project=$PROJECT port=$PORT data=$DATA image=$XYLEM_IMAGE version=$VERSION sha=$SHA"

# ── 预检（宿主侧能查的）────────────────────────────────────────────
docker info >/dev/null 2>&1 || die "docker daemon is not responding"

if [ ! -d "$DATA" ]; then
	die "data directory $DATA does not exist. Create it once as root, owned by $HOST_UID:$HOST_GID:
    sudo install -d -o $HOST_UID -g $HOST_GID $DATA"
fi
owner="$(stat -c '%u' "$DATA")"
[ "$owner" = "$HOST_UID" ] || die "data directory $DATA is owned by uid $owner, expected HOST_UID=$HOST_UID.
    Fix once with: sudo chown -R $HOST_UID:$HOST_GID $DATA"

# 铁律 2（预检）：端口占用者的 compose project 必须等于本环境 project
port_busy() { ss -ltn 2>/dev/null | grep -q ":$PORT "; }
port_owner_project() {
	docker ps --filter "publish=$PORT" --format '{{.Label "com.docker.compose.project"}}' 2>/dev/null | head -n1
}
if port_busy; then
	owner_project="$(port_owner_project)"
	if [ "$owner_project" != "$PROJECT" ]; then
		die "port $PORT is taken by project '${owner_project:-<none>}', not '$PROJECT'. Refusing to start; stop that listener first."
	fi
	say "port $PORT already served by project $PROJECT (same environment), replacing it"
fi

wait_health() {
	local i state
	for i in $(seq 1 60); do
		if curl -fsS --max-time 2 "http://127.0.0.1:$PORT/health" >/dev/null 2>&1; then
			return 0
		fi
		state="$("${COMPOSE[@]}" ps --format '{{.State}}' 2>/dev/null | head -n1 || true)"
		if [ "$state" = "exited" ] || [ "$state" = "dead" ]; then
			echo "deploy: container is $state; last logs:" >&2
			"${COMPOSE[@]}" logs --tail 20 >&2 || true
			return 1
		fi
		sleep 1
	done
	echo "deploy: /health did not answer within 60s; last logs:" >&2
	"${COMPOSE[@]}" logs --tail 20 >&2 || true
	return 1
}

# rollback 只把 .last-good 里记录的 tag 重新拉起来；不写 .last-good。
rollback() {
	local reason="$1" prev prev_version prev_sha
	echo "deploy: FAILED: $reason" >&2
	if [ "$FRESH" = "1" ]; then
		echo "deploy: FRESH=1, not rolling back. $LASTGOOD was not touched." >&2
		return 1
	fi
	if [ ! -f "$LASTGOOD" ]; then
		echo "deploy: no $LASTGOOD yet, nothing to roll back to. Fix the cause and run make deploy again." >&2
		return 1
	fi
	prev="$(sed -n 's/^image=//p' "$LASTGOOD" | head -n1)"
	prev_version="$(sed -n 's/^version=//p' "$LASTGOOD" | head -n1)"
	prev_sha="$(sed -n 's/^sha=//p' "$LASTGOOD" | head -n1)"
	[ -n "$prev" ] || { echo "deploy: $LASTGOOD has no image= line, cannot roll back." >&2; return 1; }
	echo "==> rolling back to $prev ($prev_version, $prev_sha) from $LASTGOOD" >&2
	{
		echo "XYLEM_IMAGE=$prev"
		echo "XYLEM_VERSION=$prev_version"
		echo "XYLEM_GIT_SHA=$prev_sha"
	} >>"$WORK_ENV"
	if ! "${COMPOSE[@]}" up -d; then
		echo "deploy: rollback start failed; the gateway may be down. Last good tag: $prev" >&2
		return 1
	fi
	if wait_health; then
		echo "deploy: rolled back to $prev, gateway is healthy on :$PORT" >&2
	else
		echo "deploy: rollback started $prev but :$PORT/health never answered. Check: make stable-logs" >&2
	fi
	return 1
}

if [ "$SKIP_BUILD" != "1" ]; then
	say "build $XYLEM_IMAGE (version $VERSION)"
	"${COMPOSE[@]}" -f docker-compose.build.yml build || rollback "image build failed"
	say "tag $VERSION_TAG"
	docker tag "$XYLEM_IMAGE" "$VERSION_TAG" || rollback "tagging $VERSION_TAG failed"
else
	say "SKIP_BUILD=1: using existing image $XYLEM_IMAGE"
fi

say "up"
"${COMPOSE[@]}" up -d || rollback "compose up failed (image $XYLEM_IMAGE)"
say "wait for /health on :$PORT"
wait_health || rollback "gateway never became healthy (image $XYLEM_IMAGE)"

# ── 三条铁律（起来之后再核一遍；entrypoint 已挡住前两条的显然情况）────
cid="$("${COMPOSE[@]}" ps -q gateway)"
[ -n "$cid" ] || rollback "gateway container is not running"

# 1. 属主
now_owner="$(stat -c '%u' "$DATA")"
[ "$now_owner" = "$HOST_UID" ] || rollback "data directory owner is uid $now_owner, expected $HOST_UID"

# 2. 归属：这个端口的监听者必须是我们 project 的容器
listener_project="$(port_owner_project)"
[ "$listener_project" = "$PROJECT" ] || rollback "port $PORT is served by project '${listener_project:-<none>}', not '$PROJECT'"

# 3. 一致：容器内 version == 版本 tag == 容器 label；label 里的 sha == 当前 HEAD
have="$("${COMPOSE[@]}" exec -T gateway xylem version | awk '{print $2}')"
label_version="$(docker inspect --format '{{index .Config.Labels "xylem.version"}}' "$cid")"
label_sha="$(docker inspect --format '{{index .Config.Labels "xylem.git-sha"}}' "$cid")"
run_image="$(docker inspect --format '{{.Image}}' "$cid")"
tag_image="$(docker image inspect --format '{{.Id}}' "$VERSION_TAG" 2>/dev/null || true)"

[ "$have" = "$VERSION" ] || rollback "container reports version '$have', expected '$VERSION'"
[ "$label_version" = "$VERSION" ] || rollback "container label xylem.version='$label_version', expected '$VERSION'"
[ "$label_sha" = "$SHA" ] || rollback "container label xylem.git-sha='$label_sha', expected '$SHA'"
[ "$run_image" = "$tag_image" ] || rollback "running image $run_image differs from $VERSION_TAG ($tag_image)"

# ── 成功：记 .last-good ──────────────────────────────────────────
tmp="$LASTGOOD.tmp.$$"
{
	echo "image=$XYLEM_IMAGE"
	echo "version=$VERSION"
	echo "sha=$SHA"
	echo "port=$PORT"
	echo "data=$DATA"
	echo "at=$(date -Iseconds)"
} >"$tmp"
mv -f "$tmp" "$LASTGOOD"

say "deployed"
echo "  env       $ENV_FILE"
echo "  image     $XYLEM_IMAGE ($VERSION_TAG)"
echo "  version   $VERSION"
echo "  git sha   $SHA"
echo "  data      $DATA (owner uid $now_owner)"
echo "  url       http://127.0.0.1:$PORT"
echo "  project   $PROJECT"
echo "  last-good $LASTGOOD"
