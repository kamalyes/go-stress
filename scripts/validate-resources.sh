#!/usr/bin/env bash
# 校验内置资源库（_meta.yaml 与文件一致性、必需分类与命名规范）
# 用法：scripts/validate-resources.sh
set -euo pipefail
cd "$(dirname "$0")/.."
go test ./internal/assistant/resource -run TestBuiltinResourcesValid -v
