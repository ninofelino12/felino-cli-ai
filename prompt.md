# codex-cli

Terminal TUI app in Go. It manages `codex.items` in Neon Postgres and chats with OpenRouter.

## Run

```bash
env GOMODCACHE=/home/ninofelino12/go1.23/pkg/mod go build -o codex-cli .
./codex-cli
```

## Environment

- `DATABASE_URL` / `NEON_DATABASE_URL` / `POSTGRES_URL` for Neon.
- `OPENROUTER_API_KEY` for chat.

## Database

Schema `codex`:

- `items(id, title, content, github_url, purpose, tags, created_at, updated_at)`
- `app_settings(key, value, updated_at)` stores `selected_model`.
- `chat_messages(id, role, content, model, created_at)` stores chat history.

## Features

- Sidebar lists item titles; detail panel shows selected item.
- CRUD: add, edit, delete items.
- Chat with OpenRouter; pick free models (`:free` or zero pricing).
- Selected model is saved in `codex.app_settings`.
- Chat history is loaded from `codex.chat_messages`.
- Tools: `save_file`, `read_file`, `list_dir` in the working directory.

## Keys

List screen: `a` add, `e` edit, `d` delete, `r` refresh, `c` chat, `q` quit, arrows move.

Chat screen: `Enter` send, `Up/Down` history, `Ctrl+P` model picker, `Esc` back.

Form: `Tab`/`Shift+Tab` move, `Ctrl+S` save, `Esc` cancel.

Model picker: `Up/Down` move, `Enter` select, `Esc` back.
