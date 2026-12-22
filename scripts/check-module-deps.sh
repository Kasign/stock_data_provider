#!/usr/bin/env bash
# 模块依赖与契约边界守卫：检查生产 Go 代码是否只依赖其他模块的公开面。
# 同时检查 Bootstrap 导出函数是否存在包外生产/集成测试消费者，以及业务 Schema $id 的唯一 Owner。
#
# 规则（业务目标见 doc/整体任务规划/06-联调收尾/模块自包含与组合根依赖收敛计划.md）：
#   - 同模块内部 import：允许
#   - platform/**、llm（公开 Provider Port）、adapters/storage/**（共享基础设施）：允许
#   - <module>/app、<module>/publicdto、<module>/stageport、<module>/stagecontract、<module>/contract：允许（公开 Port / DTO / 协议 / 身份契约 / 聚合契约）
#   - research/application、quant/result：允许（这两个包是项目既有公开 Application Port / 冻结契约 DTO，
#     包注释与跨模块消费者为证；不是内部实现包，禁止另建平行 DTO 造成第二权威）
#   - server -> stockqa 根包：允许（该根包是当前 StockQA 唯一公开 Application API；不允许其他模块依赖）
#   - notification/errors、quant/apperrors：允许（公开错误分类，避免消费者 import 内部实现包哨兵）
#   - <module>/bootstrap：仅 Server 允许（组合根构造入口）
#   - 其余跨模块 import：违规
#
# 用法：
#   ./scripts/check-module-deps.sh                        # 报告模式：打印违规清单，始终退出 0
#   ./scripts/check-module-deps.sh --strict               # 门禁模式：有违规则退出 1
#   ./scripts/check-module-deps.sh --baseline FILE        # 生成基线违规清单
#   ./scripts/check-module-deps.sh --against-baseline FILE
#       # 基线对比模式：当前违规必须是基线的子集（只许减少不许新增），否则退出 1
set -euo pipefail

ROOT_DIR="$(cd -- "$(dirname -- "${BASH_SOURCE[0]}")/.." && pwd)"
cd "$ROOT_DIR"

STRICT=0
BASELINE=""
AGAINST=""
MODE="报告"

while [[ $# -gt 0 ]]; do
  case "$1" in
    --strict) STRICT=1; MODE="门禁"; shift ;;
    --baseline)
      [[ $# -ge 2 ]] || { printf '--baseline 需要文件路径\n' >&2; exit 2; }
      BASELINE="$2"; shift 2 ;;
    --against-baseline)
      [[ $# -ge 2 ]] || { printf '--against-baseline 需要文件路径\n' >&2; exit 2; }
      AGAINST="$2"; shift 2 ;;
    *)
      printf '未知参数：%s\n用法：%s [--strict] [--baseline FILE] [--against-baseline FILE]\n' "$1" "$0" >&2
      exit 2 ;;
  esac
done

PREFIX='example.com/stock-analysis-flow/internal/'

is_allowed() {
  local src="$1" dst="$2" sub="$3" head=""
  [[ "$src" == "$dst" ]] && return 0
  [[ "$dst" == "platform" ]] && return 0
  [[ "$dst" == "llm" && -z "$sub" ]] && return 0
  [[ "$dst" == "adapters" && "$sub" == storage/* ]] && return 0
  [[ "$dst" == "research" && "$sub" == "application" ]] && return 0
  [[ "$dst" == "quant" && "$sub" == "result" ]] && return 0
  [[ "$dst" == "stockqa" && -z "$sub" && "$src" == "server" ]] && return 0
  [[ "$dst" == "notification" && "$sub" == "errors" ]] && return 0
  [[ "$dst" == "quant" && "$sub" == "apperrors" ]] && return 0
  if [[ -n "$sub" ]]; then
    head="${sub%%/*}"
    [[ "$head" == "app" || "$head" == "publicdto" || "$head" == "stageport" || "$head" == "stagecontract" || "$head" == "contract" ]] && return 0
    [[ "$head" == "bootstrap" && "$src" == "server" ]] && return 0
  fi
  return 1
}

violations=0
checked=0
tmp_current="$(mktemp)"
trap 'rm -f "$tmp_current"' EXIT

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
      line="${file}:${lineno}: ${imp}"
      printf '%s\n' "$line"
      printf '%s\n' "$line" >> "$tmp_current"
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

printf '\n扫描跨模块 import：%s 处；违规：%s 处（模式：%s）\n' "$checked" "$violations" "$MODE"

if [[ -n "$BASELINE" ]]; then
  sort "$tmp_current" > "$BASELINE"
  printf '基线已写入：%s（%s 处违规）\n' "$BASELINE" "$violations"
fi

if [[ -n "$AGAINST" ]]; then
  if [[ ! -f "$AGAINST" ]]; then
    printf '基线文件不存在：%s\n' "$AGAINST" >&2
    exit 2
  fi
  tmp_added="$(mktemp)"
  comm -23 <(sort "$tmp_current") <(sort "$AGAINST") > "$tmp_added"
  added="$(wc -l < "$tmp_added" | tr -d ' ')"
  if [[ "$added" -gt 0 ]]; then
    printf '新增跨模块内部依赖 %s 处（基线文件：%s）：\n' "$added" "$AGAINST" >&2
    cat "$tmp_added" >&2
    rm -f "$tmp_added"
    exit 1
  fi
  rm -f "$tmp_added"
  printf '基线对比通过：无新增违规（当前 %s 处，基线 %s 处）\n' \
    "$violations" "$(wc -l < "$AGAINST" | tr -d ' ')"
fi

contract_guard_args=()
if [[ "$STRICT" -eq 1 ]]; then
  contract_guard_args+=(--strict)
fi
go run ./scripts/check-module-contracts.go "${contract_guard_args[@]}"

if [[ "$STRICT" -eq 1 && "$violations" -gt 0 ]]; then
  exit 1
fi
