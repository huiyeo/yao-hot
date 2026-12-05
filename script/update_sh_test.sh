#!/usr/bin/env bash
# 在无 docker 的机器上验证 deploy/update.sh 的控制流：用假的 docker/curl 充当外部依赖。
set -uo pipefail

REPO_DIR="$(cd "$(dirname "$0")/.." && pwd)"
WORK="$(mktemp -d)"
mkdir -p "${WORK}/bin"

cat > "${WORK}/bin/docker" <<'FAKE'
#!/usr/bin/env bash
echo "docker $*" >> "${LOG}"
case "$1" in
  image)
    printf '%s\n' "${FAKE_DIGEST:-ghcr.io/huiyeo/yao-hot@sha256:deadbeef}"
    ;;
  compose)
    ref="$(sed -n 's/^YAO_HOT_IMAGE=//p' "${PROJECT_DIR}/.env" 2>/dev/null || true)"
    case " $* " in
      *" pull "*)
        if [[ "${FAKE_PULL_FAIL:-0}" == "1" && "${ref}" != *oldold* ]]; then
          echo "pull boom" >&2; exit 125
        fi ;;
      *" up "*)
        if [[ "${FAKE_UP_FAIL:-0}" == "1" && "${ref}" != *oldold* ]]; then
          echo "up boom" >&2; exit 1
        fi ;;
    esac
    exit 0
    ;;
esac
exit 0
FAKE

cat > "${WORK}/bin/curl" <<'FAKE'
#!/usr/bin/env bash
[[ "${FAKE_HEALTHY:-1}" == "1" ]]
FAKE

chmod +x "${WORK}/bin/docker" "${WORK}/bin/curl"
export PATH="${WORK}/bin:${PATH}"

fail=0
run() { # name expect_exit expect_grep [ENV=VAL ...]
  local name="$1" want_exit="$2" want_grep="$3"; shift 3
  export LOG="${WORK}/${name}.log"; : > "${LOG}"
  export PROJECT_DIR="${WORK}/proj-${name}"; rm -rf "${PROJECT_DIR}"; mkdir -p "${PROJECT_DIR}"
  export STATE_FILE="${WORK}/${name}.state"; rm -f "${STATE_FILE}"
  [[ -n "${PREV_SEED:-}" ]] && printf '%s\n' "${PREV_SEED}" > "${STATE_FILE}"
  local out rc
  out="$(env "$@" bash "${REPO_DIR}/deploy/update.sh" 2>&1)"; rc=$?
  printf '%s' "${out}" > "${WORK}/${name}.out"
  if [[ "${rc}" != "${want_exit}" ]]; then
    echo "FAIL ${name}: exit=${rc} want=${want_exit}"; echo "${out}"; fail=1; return
  fi
  if [[ -n "${want_grep}" && "${out}" != *"${want_grep}"* ]]; then
    echo "FAIL ${name}: 输出缺少「${want_grep}」"; echo "${out}"; fail=1; return
  fi
  echo "ok   ${name}"
}

check() { # label file pattern
  if grep -qF "$3" "$2"; then echo "ok   $1"; else echo "FAIL $1"; fail=1; fi
}
check_not() { # label file pattern
  if grep -qF "$3" "$2"; then echo "FAIL $1"; fail=1; else echo "ok   $1"; fi
}

# 1. 首次部署成功 → 状态文件写 digest，.env 指向 latest
PREV_SEED="" run success 0 "健康检查通过" HEALTH_TRIES=1 FAKE_HEALTHY=1
check "success.state=digest" "${WORK}/success.state" "sha256:deadbeef"
check ".env=latest" "${WORK}/proj-success/.env" "YAO_HOT_IMAGE=ghcr.io/huiyeo/yao-hot:latest"

# 2. 拉取失败但有上一个 digest → 回退成功，脚本仍以 1 退出，状态文件不被覆盖
PREV_SEED="ghcr.io/huiyeo/yao-hot@sha256:oldold" run rollback 1 "已回退到" HEALTH_TRIES=1 FAKE_PULL_FAIL=1
check_not "rollback.state 未覆盖" "${WORK}/rollback.state" "sha256:deadbeef"
check ".env=回退镜像" "${WORK}/proj-rollback/.env" "YAO_HOT_IMAGE=ghcr.io/huiyeo/yao-hot@sha256:oldold"

# 3. 首次部署拉取失败、无上一个 → 停掉容器后退出
PREV_SEED="" run firstfail 1 "首次部署失败" HEALTH_TRIES=1 FAKE_PULL_FAIL=1
check "firstfail 调用 compose down" "${WORK}/firstfail.log" " down"

# 4. 状态文件就是 latest、探测失败 → 无不同镜像可回退，停容器
PREV_SEED="ghcr.io/huiyeo/yao-hot:latest" run samefail 1 "没有不同的镜像可回退" HEALTH_TRIES=1 FAKE_HEALTHY=0
check "samefail 调用 compose down" "${WORK}/samefail.log" " down"

# 5. VERSION=v1.0.1 → 拼成 repo:tag
PREV_SEED="" run tagform 0 "" HEALTH_TRIES=1 FAKE_HEALTHY=1 VERSION=v1.0.1
check "VERSION 拼成完整引用" "${WORK}/proj-tagform/.env" "YAO_HOT_IMAGE=ghcr.io/huiyeo/yao-hot:v1.0.1"

# 6. 启动失败（非拉取）也走回退
PREV_SEED="ghcr.io/huiyeo/yao-hot@sha256:oldold" run upfail 1 "已回退到" HEALTH_TRIES=1 FAKE_UP_FAIL=1
check "upfail .env=回退镜像" "${WORK}/proj-upfail/.env" "YAO_HOT_IMAGE=ghcr.io/huiyeo/yao-hot@sha256:oldold"

# 7. R2 凭据为空时打印未启用提示与补齐方法
R2_EMPTY_ENV="${WORK}/r2-empty.env"
printf 'YAO_HOT_R2_BUCKET=\nYAO_HOT_R2_ACCESS_KEY_ID=\nYAO_HOT_R2_SECRET_ACCESS_KEY=\n' > "${R2_EMPTY_ENV}"
PREV_SEED="" run r2warn 0 "R2 每日备份未启用" HEALTH_TRIES=1 FAKE_HEALTHY=1 ENV_FILE="${R2_EMPTY_ENV}"
check "r2warn 提示补齐方法" "${WORK}/r2warn.out" "补齐方法"

rm -rf "${WORK}"
exit "${fail}"
