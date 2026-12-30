SHELL := bash

info: menu select

menu:
	echo "1 make start                - build, then start Claude Code with the tablet connected"
	echo "2 make build                - compile the drawing app for the tablet"
	echo "3 make test                 - check and test the drawing app (tablet not needed)"
	echo "4 make tools                - agent tools: local changes and updates"
	echo "5 make tools_update         - update the agent tools, then show what changed"
	echo "6 make update_phony         - update .PHONY in Makefile"
	echo "7 make quiz                 - run a quiz from quizzes/ on the tablet"
	echo "8 make install              - build, then make the tablet available in all your projects"
	echo "9 make uninstall            - undo make install"

# Runs the choice directly, not through a pipe: Claude Code needs the terminal as its stdin.
select:
	read -p ">>> " P ; CMD=$$("$(MAKE)" --no-print-directory menu | grep "^$$P " | cut -d ' ' -f2-3) ; $$CMD

.SILENT:

.PHONY: info menu select start build install uninstall quiz test tools tools_update update_phony 

# The tablet is a 32-bit ARM Linux machine.
ARM := CGO_ENABLED=0 GOOS=linux GOARCH=arm GOARM=7

start: build
	claude --dangerously-load-development-channels server:remarkable

build:
	cd tablet && $(ARM) go build -ldflags='-s -w' -o build/claude-draw .
	echo "built tablet/build/claude-draw"

# User scope: one registration that works in every project. Run again if this folder moves.
install:
	for tool in uv go claude; do \
		command -v $$tool >/dev/null || { echo "$$tool is not installed"; exit 1; }; \
	done
	"$(MAKE)" --no-print-directory build
	claude mcp remove --scope user remarkable >/dev/null 2>&1 || true
	claude mcp add --scope user remarkable -- uv run --quiet --script "$(CURDIR)/mac/server.py"
	echo
	echo "Installed. Start Claude Code in any project with:"
	echo "  claude --dangerously-load-development-channels server:remarkable"
	echo "and say: let's talk on the tablet"

uninstall:
	claude mcp remove --scope user remarkable

quiz: build
	uv run --quiet --script mac/quiz.py $(QUIZ)

test:
	cd tablet && $(ARM) go vet . && go test ./...

tools:
	command -v ast >/dev/null || { echo "ast is not installed: see https://epatel.github.io/ai-setup-tool/"; exit 1; }
	ast status

tools_update:
	command -v ast >/dev/null || { echo "ast is not installed: see https://epatel.github.io/ai-setup-tool/"; exit 1; }
	ast update
	git diff --stat

update_phony:
	echo "##### Updating .PHONY targets #####"
	targets=$$(grep -E '^[a-zA-Z_][a-zA-Z0-9_-]*:' Makefile | grep -v '=' | cut -d: -f1 | tr '\n' ' '); \
	sed -i.bak "s/^\.PHONY:.*/.PHONY: $$targets/" Makefile && \
	echo "Updated .PHONY: $$targets" && \
	rm -f Makefile.bak
