#!/bin/bash
# update-history.sh — Atualiza HISTORICO-SESSAO.md após commits (somente local)
# Registra: timestamp, autor, mensagem, PR/feature, arquivos modificados

GIT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
HISTORY_FILE="${GIT_DIR}/docs/HISTORICO-SESSAO.md"

git_repo() {
    env -u GIT_DIR -u GIT_WORK_TREE -u GIT_INDEX_FILE git -C "$GIT_DIR" "$@"
}

if [ -z "$(git_repo log --oneline -1 2>/dev/null)" ]; then
    exit 0
fi

COMMIT_HASH=$(git_repo log -1 --format="%H")
if [ -z "$COMMIT_HASH" ]; then
    exit 0
fi

COMMIT_MSG=$(git_repo log -1 --format="%s")
COMMIT_AUTHOR=$(git_repo log -1 --format="%an")
COMMIT_DATE=$(git_repo log -1 --format="%ad" --date=short)
COMMIT_SHORT="${COMMIT_HASH:0:8}"
PR_REF=$(echo "$COMMIT_MSG" | grep -oE '#[0-9]+' || true)

FILES_CHANGED=$(git_repo diff-tree --no-commit-id -r --name-only HEAD~1 HEAD 2>/dev/null | wc -l)
FILES_LIST=$(git_repo diff-tree --no-commit-id -r --name-only HEAD~1 HEAD 2>/dev/null | paste -sd " " || echo "")

TIMESTAMP=$(date '+%Y-%m-%d %H:%M:%S')
mkdir -p "$(dirname "$HISTORY_FILE")"

if ! grep -q "^## Últimas alterações" "$HISTORY_FILE" 2>/dev/null; then
    echo "" >> "$HISTORY_FILE"
    echo "## Últimas alterações" >> "$HISTORY_FILE"
fi

echo "" >> "$HISTORY_FILE"
echo "### Commit ${COMMIT_SHORT} — ${TIMESTAMP}" >> "$HISTORY_FILE"
echo "**Autor**: ${COMMIT_AUTHOR}" >> "$HISTORY_FILE"
echo "**Mensagem**: ${COMMIT_MSG}" >> "$HISTORY_FILE"
if [ -n "$PR_REF" ]; then
    echo "**PR/Feature**: ${PR_REF}" >> "$HISTORY_FILE"
fi
echo "**Arquivos modificados**: ${FILES_CHANGED} arquivos" >> "$HISTORY_FILE"
echo "" >> "$HISTORY_FILE"

echo "Histórico atualizado: ${HISTORY_FILE}"
