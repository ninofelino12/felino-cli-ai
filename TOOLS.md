# Tools in codex-cli chat

Chat uses OpenRouter function calling. Tools are defined in `main.go`.

## Add a tool

1. Add a schema entry to `chatTools` (name, description, parameters).
2. Add a case in `executeTool(name, argsJSON)` that runs the action and returns a string result.
3. Keep paths inside the working directory using `safePath`.

## Example: save_file

- Schema name: `save_file`
- Args: `path` (string), `content` (string)
- Action: creates parent dirs, writes file, returns `saved file: <path>`

## Safety

- `safePath` blocks paths outside `os.Getwd()`.
- Tools run synchronously in the background command and return text to the model.

## Notes

- Models must support tool calling; otherwise OpenRouter may return an error.
- Tool results are appended as `role: tool` messages in the request loop.
- The UI shows tool results as `tool:` messages in chat.
