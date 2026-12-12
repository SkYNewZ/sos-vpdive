#!/usr/bin/env bash
# PostToolUse(Edit|Write|NotebookEdit): formats the edited file. Silent, never blocks, ignores unmanaged files.
f=$(jq -r '.tool_input.file_path // .tool_input.notebook_path // empty' 2>/dev/null)
[ -f "$f" ] || exit 0
root="${CLAUDE_PROJECT_DIR:-.}"
case "$f" in
*.go)
	command -v gofmt >/dev/null && gofmt -w "$f"
	;;
*.rs)
	# rustfmt on a single file does not read the edition from Cargo.toml.
	edition=$(sed -n 's/^edition *= *"\([0-9]*\)".*/\1/p' "$root/Cargo.toml" 2>/dev/null | head -1)
	command -v rustfmt >/dev/null && rustfmt --edition "${edition:-2021}" "$f"
	;;
*.py | *.pyi)
	if [ -x "$root/.venv/bin/ruff" ]; then "$root/.venv/bin/ruff" format "$f"; else command -v ruff >/dev/null && ruff format "$f"; fi
	;;
*.ts | *.tsx | *.js | *.jsx | *.mjs | *.cjs | *.json | *.jsonc | *.css)
	# Same choice as `make fmt`: Biome when the project configures it or has nothing else.
	if [ -x "$root/node_modules/.bin/biome" ] &&
		{ [ -f "$root/biome.json" ] || [ -f "$root/biome.jsonc" ] || [ ! -x "$root/node_modules/.bin/prettier" ]; }; then
		"$root/node_modules/.bin/biome" format --write --no-errors-on-unmatched "$f"
	elif [ -x "$root/node_modules/.bin/prettier" ]; then
		"$root/node_modules/.bin/prettier" --write --log-level silent "$f"
	fi
	;;
esac >/dev/null 2>&1
exit 0
