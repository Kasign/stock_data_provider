#!/usr/bin/env bash
# 跨模块依赖守卫：检查生产 Go 代码是否只依赖其他模块的公开面。
#
# 规则（业务目标见 doc/整体任务规划/06-联调收尾/模块自包含与组合根依赖收敛计划.md）：
#   - 同模块内部 import：允许
#   - platform/**、llm（公开 Provider Port）、adapters/storage/**（共享基础设施）：允许
#   - <module>/app、<module>/publicdto、<module>/stageport：允许（公开 Port / 公开 DTO / 公开协议）
#   - research/application、quant/result：允许（这两个包是项目既有公开 Application Port / 冻结契约 DTO，
#     包注释与跨模块消费者为证；不是内部实现包，禁止另建平行 DTO 造成第二权威）
#   - <module>/bootstrap：仅 Server 允许（组合根构造入口）
#   - 其余跨模块 import：违规
#
# 用法：
#   ./scripts/check-module-deps.sh            # 报告模式：打印违规清单，始终退出 0
#   ./scripts/check-module-deps.sh --strict   # 门禁模式：有违规则退出 1
set -euo pipefail

ROOT_DIR="$(cd -- "$(dirname -- "${BASH_SOURCE[0]}")/.." && pwd)"
cd "$ROOT_DIR"

STRICT=0
if [[ "${1:-}" == "--strict" ]]; then
  STRICT=1
elif [[ -n "${1:-}" ]]; then
  printf '未知参数：%s\n用法：%s [--strict]\n' "$1" "$0" >&2
  exit 2
fi

PREFIX='example.com/stock-analysis-flow/internal/'

is_allowed() {
  local src="$1" dst="$2" sub="$3" head=""
  [[ "$src" == "$dst" ]] && return 0
  [[ "$dst" == "platform" ]] && return 0
  [[ "$dst" == "llm" && -z "$sub" ]] && return 0
  [[ "$dst" == "adapters" && "$sub" == storage/* ]] && return 0
  [[ "$dst" == "research" && "$sub" == "application" ]] && return 0
  [[ "$dst" == "quant" && "$sub" == "result" ]] && return 0
  if [[ -n "$sub" ]]; then
    head="${sub%%/*}"
    [[ "$head" == "app" || "$head" == "publicdto" || "$head" == "stageport" ]] && return 0
    [[ "$head" == "bootstrap" && "$src" == "server" ]] && return 0
  fi
  return 1
}

violations=0
checked=0

while IFS= read -r file; do
  src="$(printf '%s' "$file" | cut -d/ -f2)"
  while IFS=$'\t' read -r lineno imp; do
    [[ -z "$imp" ]] && continue
    checked=$((checked + 1))
    rest="${imp#"$PREFIX"}"
    dst="${rest%%/*}"
    sub=""
    [[ "$rest" == */* ]] && sub="${rest#*/}"
    if ! is_allowed "$src" "$dst" "$sub"; then
      printf '%s:%s: %s\n' "$file" "$lineno" "$imp"
      violations=$((violations + 1))
    fi
  done < <(awk -v p="$PREFIX" '
    {
      rest = $0
      while ((i = index(rest, "\"" p)) > 0) {
        tail = substr(rest, i + 1)
        j = index(tail, "\"")
        if (j == 0) break
        print NR "\t" substr(tail, 1, j - 1)
        rest = substr(tail, j + 1)
      }
    }
  ' "$file")
done < <(find internal -type f -name '*.go' ! -name '*_test.go' ! -path '*/testdata/*' ! -path '*/testutil/*' | sort)

printf '\n扫描跨模块 import：%s 处；违规：%s 处（模式：%s）\n' \
  "$checked" "$violations" "$([[ "$STRICT" -eq 1 ]] && printf '门禁' || printf '报告')"

if [[ "$STRICT" -eq 1 && "$violations" -gt 0 ]]; then
  exit 1
fi
