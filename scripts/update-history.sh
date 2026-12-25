#!/bin/bash
# update-history.sh — Atualiza HISTORICO-SESSAO.md após commits
# Registra: timestamp, autor, mensagem, PR/feature, arquivos modificados

GIT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
HISTORY_FILE="${GIT_DIR}/docs/HISTORICO-SESSAO.md"

# Se não houver commits, nothing a fazer
if [ -z "$(git -C "$GIT_DIR" log --oneline -1 2>/dev/null)" ]; then
    exit 0
fi

# Obter informações do último commit
COMMIT_HASH=$(git -C "$GIT_DIR" log -1 --format="%H")
if [ -z "$COMMIT_HASH" ]; then
    exit 0
fi

COMMIT_MSG=$(git -C "$GIT_DIR" log -1 --format="%s")
COMMIT_AUTHOR=$(git -C "$GIT_DIR" log -1 --format="%an")
COMMIT_DATE=$(git -C "$GIT_DIR" log -1 --format="%ad" --date=short)
COMMIT_SHORT="${COMMIT_HASH:0:8}"

# Determinar PR/Feature referenciada no commit
PR_REF=$(echo "$COMMIT_MSG" | grep -oE '#[0-9]+' || true)

# Obter arquivos modificados neste commit
FILES_CHANGED=$(git -C "$GIT_DIR" diff-tree --no-commit-id -r --name-only HEAD~1 HEAD 2>/dev/null | wc -l)
FILES_LIST=$(git -C "$GIT_DIR" diff-tree --no-commit-id -r --name-only HEAD~1 HEAD 2>/dev/null | paste -sd " " || echo "")

# Append history entry
TIMESTAMP=$(date '+%Y-%m-%d %H:%M:%S')

# Inicializar a seção de últimas alterações se não existir
if ! grep -q "^## Últimas alterações" "$HISTORY_FILE" 2>/dev/null; then
    echo "" >> "$HISTORY_FILE"
    echo "## Últimas alterações" >> "$HISTORY_FILE"
fi

# Adicionar entrada de histórico
echo "" >> "$HISTORY_FILE"
echo "### Commit ${COMMIT_SHORT} — ${TIMESTAMP}" >> "$HISTORY_FILE"
echo "**Autor**: ${COMMIT_AUTHOR}" >> "$HISTORY_FILE"
echo "**Mensagem**: ${COMMIT_MSG}" >> "$HISTORY_FILE"
if [ -n "$PR_REF" ]; then
    echo "**PR/Feature**: ${PR_REF}" >> "$HISTORY_FILE"
fi
echo "**Arquivos modificados**: ${FILES_CHANGED} arquivos" >> "$HISTORY_FILE"
echo "" >> "$HISTORY_FILE"

# Manter apenas as últimas 50 entradas (opcional)
# tail -n 50 "$HISTORY_FILE" > "$HISTORY_FILE.tmp" && mv "$HISTORY_FILE.tmp" "$HISTORY_FILE"

echo "Histórico atualizado: ${HISTORY_FILE}"