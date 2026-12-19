package main

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/charmbracelet/bubbles/textarea"
	"github.com/charmbracelet/bubbles/textinput"
	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
	"github.com/jackc/pgx/v5"
	"github.com/joho/godotenv"
)

type chatMsg struct {
	Role    string
	Content string
	Model   string
}

type Item struct {
	ID        int
	Title     string
	Content   string
	GithubURL string
	Purpose   string
	Tags      []string
	CreatedAt time.Time
	UpdatedAt time.Time
}

var conn *pgx.Conn

func envFirst(keys ...string) string {
	for _, k := range keys {
		if v := os.Getenv(k); v != "" {
			return v
		}
	}
	return ""
}

// need os import
// (added below via separate import)

func loadEnv() {
	_ = godotenv.Load()
	_ = godotenv.Load(".env")
}

func connectDB(ctx context.Context) error {
	url := envFirst("DATABASE_URL", "NEON_DATABASE_URL", "POSTGRES_URL")
	if url == "" {
		return fmt.Errorf("DATABASE_URL / NEON_DATABASE_URL / POSTGRES_URL not set")
	}
	c, err := pgx.Connect(ctx, url)
	if err != nil {
		return err
	}
	conn = c
	return nil
}

func initSchema(ctx context.Context) error {
	sql := `
CREATE SCHEMA IF NOT EXISTS codex;
CREATE TABLE IF NOT EXISTS codex.items (
  id serial PRIMARY KEY,
  title text NOT NULL,
  content text NOT NULL DEFAULT '',
  github_url text NOT NULL DEFAULT '',
  purpose text NOT NULL DEFAULT '',
  created_at timestamptz NOT NULL DEFAULT now(),
  updated_at timestamptz NOT NULL DEFAULT now(),
  tags text[] NOT NULL DEFAULT '{}'
);
ALTER TABLE codex.items ADD COLUMN IF NOT EXISTS tags text[] NOT NULL DEFAULT '{}';
CREATE TABLE IF NOT EXISTS codex.app_settings (
  key text PRIMARY KEY,
  value text NOT NULL,
  updated_at timestamptz NOT NULL DEFAULT now()
);
CREATE TABLE IF NOT EXISTS codex.chat_messages (
  id serial PRIMARY KEY,
  role text NOT NULL,
  content text NOT NULL,
  model text NOT NULL DEFAULT '',
  created_at timestamptz NOT NULL DEFAULT now()
);
`
	_, err := conn.Exec(ctx, sql)
	return err
}

func getSetting(ctx context.Context, key string) (string, error) {
	var v string
	err := conn.QueryRow(ctx, `SELECT value FROM codex.app_settings WHERE key=$1`, key).Scan(&v)
	return v, err
}

func setSetting(ctx context.Context, key, value string) error {
	_, err := conn.Exec(ctx, `INSERT INTO codex.app_settings (key,value,updated_at) VALUES ($1,$2,now()) ON CONFLICT (key) DO UPDATE SET value=EXCLUDED.value, updated_at=now()`, key, value)
	return err
}

func loadChatMessages(ctx context.Context, limit int) ([]chatMsg, error) {
	rows, err := conn.Query(ctx, `SELECT role,content,model FROM codex.chat_messages ORDER BY id DESC LIMIT $1`, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []chatMsg
	for rows.Next() {
		var m chatMsg
		if err := rows.Scan(&m.Role, &m.Content, &m.Model); err != nil {
			return nil, err
		}
		out = append(out, m)
	}
	// reverse to chronological
	for i, j := 0, len(out)-1; i < j; i, j = i+1, j-1 {
		out[i], out[j] = out[j], out[i]
	}
	return out, rows.Err()
}

func insertChatMessage(ctx context.Context, role, content, model string) error {
	_, err := conn.Exec(ctx, `INSERT INTO codex.chat_messages (role,content,model) VALUES ($1,$2,$3)`, role, content, model)
	return err
}

func splitTags(s string) []string {
	if strings.TrimSpace(s) == "" {
		return []string{}
	}
	parts := strings.Split(s, ",")
	out := []string{}
	for _, p := range parts {
		t := strings.TrimSpace(p)
		if t != "" {
			out = append(out, t)
		}
	}
	return out
}

func tagsStr(tags []string) string {
	return strings.Join(tags, ", ")
}

func listItems(ctx context.Context) ([]Item, error) {
	rows, err := conn.Query(ctx, `SELECT id,title,content,github_url,purpose,tags,created_at,updated_at FROM codex.items ORDER BY id DESC`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var items []Item
	for rows.Next() {
		var it Item
		if err := rows.Scan(&it.ID, &it.Title, &it.Content, &it.GithubURL, &it.Purpose, &it.Tags, &it.CreatedAt, &it.UpdatedAt); err != nil {
			return nil, err
		}
		items = append(items, it)
	}
	return items, rows.Err()
}

func getItem(ctx context.Context, id int) (Item, error) {
	var it Item
	err := conn.QueryRow(ctx, `SELECT id,title,content,github_url,purpose,tags,created_at,updated_at FROM codex.items WHERE id=$1`, id).
		Scan(&it.ID, &it.Title, &it.Content, &it.GithubURL, &it.Purpose, &it.Tags, &it.CreatedAt, &it.UpdatedAt)
	return it, err
}

func addItem(ctx context.Context, it Item) (Item, error) {
	err := conn.QueryRow(ctx, `INSERT INTO codex.items (title,content,github_url,purpose,tags) VALUES ($1,$2,$3,$4,$5) RETURNING id,created_at,updated_at`,
		it.Title, it.Content, it.GithubURL, it.Purpose, it.Tags).
		Scan(&it.ID, &it.CreatedAt, &it.UpdatedAt)
	return it, err
}

func updateItem(ctx context.Context, it Item) (Item, error) {
	err := conn.QueryRow(ctx, `UPDATE codex.items SET title=$1,content=$2,github_url=$3,purpose=$4,tags=$5,updated_at=now() WHERE id=$6 RETURNING created_at,updated_at`,
		it.Title, it.Content, it.GithubURL, it.Purpose, it.Tags, it.ID).
		Scan(&it.CreatedAt, &it.UpdatedAt)
	return it, err
}

func deleteItem(ctx context.Context, id int) error {
	_, err := conn.Exec(ctx, `DELETE FROM codex.items WHERE id=$1`, id)
	return err
}

// ---------- Bubble Tea ----------

type screen int

const (
	screenList screen = iota
	screenForm
	screenConfirmDelete
	screenChat
	screenModelPicker
)

type itemsLoadedMsg struct {
	items []Item
	err   error
}

type settingsLoadedMsg struct {
	model string
	err   error
}

type chatLoadedMsg struct {
	messages []chatMsg
	err      error
}

type freeModelsLoadedMsg struct {
	models []ORModel
	err    error
}

type chatReplyMsg struct {
	content string
	toolLog string
	err     error
}

type itemSavedMsg struct {
	item Item
	err  error
}

type itemDeletedMsg struct {
	err error
}

type model struct {
	items  []Item
	cursor int
	screen screen

	titleInput   textinput.Model
	urlInput     textinput.Model
	purposeInput textinput.Model
	tagsInput    textinput.Model
	contentInput textarea.Model
	focus        int
	editingID    int

	// chat
	chatInput     textinput.Model
	chatMessages  []chatMsg
	chatHistory   []string
	historyIdx    int
	freeModels    []ORModel
	modelCursor   int
	selectedModel string
	chatLoading   bool

	status string
	err    error

	width  int
	height int
}

type ORModel struct {
	ID      string `json:"id"`
	Name    string `json:"name"`
	Pricing struct {
		Prompt     string `json:"prompt"`
		Completion string `json:"completion"`
	} `json:"pricing"`
}

type ORModelsResponse struct {
	Data []ORModel `json:"data"`
}

func newModel() model {
	ti := textinput.New()
	ti.Placeholder = "Title (required)"
	ti.CharLimit = 200

	ui := textinput.New()
	ui.Placeholder = "https://github.com/..."

	pi := textinput.New()
	pi.Placeholder = "purpose"

	tgi := textinput.New()
	tgi.Placeholder = "go, esp32 (comma separated)"

	ca := textarea.New()
	ca.Placeholder = "content"

	ci := textinput.New()
	ci.Placeholder = "Type message and press enter..."
	ci.CharLimit = 4000

	return model{
		titleInput:   ti,
		urlInput:     ui,
		purposeInput: pi,
		tagsInput:    tgi,
		contentInput: ca,
		chatInput:    ci,
	}
}

func (m model) Init() tea.Cmd {
	return tea.Batch(loadItemsCmd, loadSettingsCmd, loadChatCmd, fetchFreeModelsCmd)
}

func loadItemsCmd() tea.Msg {
	items, err := listItems(context.Background())
	return itemsLoadedMsg{items: items, err: err}
}

func loadSettingsCmd() tea.Msg {
	v, err := getSetting(context.Background(), "selected_model")
	return settingsLoadedMsg{model: v, err: err}
}

func loadChatCmd() tea.Msg {
	msgs, err := loadChatMessages(context.Background(), 50)
	return chatLoadedMsg{messages: msgs, err: err}
}

func fetchFreeModelsCmd() tea.Msg {
	models, err := fetchFreeModels()
	return freeModelsLoadedMsg{models: models, err: err}
}

func fetchFreeModels() ([]ORModel, error) {
	req, _ := http.NewRequest("GET", "https://openrouter.ai/api/v1/models", nil)
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(resp.Body)
	var r ORModelsResponse
	if err := json.Unmarshal(body, &r); err != nil {
		return nil, err
	}
	var out []ORModel
	for _, m := range r.Data {
		isFree := strings.HasSuffix(m.ID, ":free")
		if !isFree && m.Pricing.Prompt == "0" && m.Pricing.Completion == "0" {
			isFree = true
		}
		if isFree {
			out = append(out, m)
		}
	}
	return out, nil
}

var chatTools = []map[string]any{
	{
		"type": "function",
		"function": map[string]any{
			"name":        "save_file",
			"description": "Save text content to a file in the current working directory",
			"parameters": map[string]any{
				"type": "object",
				"properties": map[string]any{
					"path":    map[string]any{"type": "string", "description": "Relative file path"},
					"content": map[string]any{"type": "string", "description": "Text content to write"},
				},
				"required": []string{"path", "content"},
			},
		},
	},
	{
		"type": "function",
		"function": map[string]any{
			"name":        "read_file",
			"description": "Read a text file from the current working directory",
			"parameters": map[string]any{
				"type": "object",
				"properties": map[string]any{
					"path": map[string]any{"type": "string", "description": "Relative file path"},
				},
				"required": []string{"path"},
			},
		},
	},
	{
		"type": "function",
		"function": map[string]any{
			"name":        "list_dir",
			"description": "List files and folders in a directory",
			"parameters": map[string]any{
				"type": "object",
				"properties": map[string]any{
					"path": map[string]any{"type": "string", "description": "Relative directory path (empty for root)"},
				},
			},
		},
	},
}

func safePath(rel string) (string, error) {
	cwd, err := os.Getwd()
	if err != nil {
		return "", err
	}
	if rel == "" {
		rel = "."
	}
	p := filepath.Clean(filepath.Join(cwd, rel))
	if p != cwd && !strings.HasPrefix(p, cwd+string(os.PathSeparator)) {
		return "", fmt.Errorf("path outside working directory")
	}
	return p, nil
}

func executeTool(name, argsJSON string) string {
	switch name {
	case "save_file":
		var a struct {
			Path    string `json:"path"`
			Content string `json:"content"`
		}
		if err := json.Unmarshal([]byte(argsJSON), &a); err != nil {
			return "error: " + err.Error()
		}
		p, err := safePath(a.Path)
		if err != nil {
			return "error: " + err.Error()
		}
		if err := os.MkdirAll(filepath.Dir(p), 0755); err != nil {
			return "error: " + err.Error()
		}
		if err := os.WriteFile(p, []byte(a.Content), 0644); err != nil {
			return "error: " + err.Error()
		}
		return "saved file: " + a.Path
	case "read_file":
		var a struct {
			Path string `json:"path"`
		}
		if err := json.Unmarshal([]byte(argsJSON), &a); err != nil {
			return "error: " + err.Error()
		}
		p, err := safePath(a.Path)
		if err != nil {
			return "error: " + err.Error()
		}
		b, err := os.ReadFile(p)
		if err != nil {
			return "error: " + err.Error()
		}
		return string(b)
	case "list_dir":
		var a struct {
			Path string `json:"path"`
		}
		if err := json.Unmarshal([]byte(argsJSON), &a); err != nil {
			return "error: " + err.Error()
		}
		p, err := safePath(a.Path)
		if err != nil {
			return "error: " + err.Error()
		}
		entries, err := os.ReadDir(p)
		if err != nil {
			return "error: " + err.Error()
		}
		var names []string
		for _, e := range entries {
			name := e.Name()
			if e.IsDir() {
				name += "/"
			}
			names = append(names, name)
		}
		return strings.Join(names, "\n")
	default:
		return "error: unknown tool " + name
	}
}

func sendChatCmd(model string, history []chatMsg, userMsg string) tea.Cmd {
	return func() tea.Msg {
		msgs := []map[string]any{}
		for _, m := range history {
			msgs = append(msgs, map[string]any{"role": m.Role, "content": m.Content})
		}
		msgs = append(msgs, map[string]any{"role": "user", "content": userMsg})

		var toolLog strings.Builder
		for step := 0; step < 6; step++ {
			body, _ := json.Marshal(map[string]any{
				"model":    model,
				"messages": msgs,
				"tools":    chatTools,
			})
			req, _ := http.NewRequest("POST", "https://openrouter.ai/api/v1/chat/completions", bytes.NewReader(body))
			req.Header.Set("Authorization", "Bearer "+os.Getenv("OPENROUTER_API_KEY"))
			req.Header.Set("Content-Type", "application/json")
			resp, err := http.DefaultClient.Do(req)
			if err != nil {
				return chatReplyMsg{err: err}
			}
			b, _ := io.ReadAll(resp.Body)
			resp.Body.Close()
			var r struct {
				Choices []struct {
					Message struct {
						Content   string `json:"content"`
						ToolCalls []struct {
							ID       string `json:"id"`
							Type     string `json:"type"`
							Function struct {
								Name      string `json:"name"`
								Arguments string `json:"arguments"`
							} `json:"function"`
						} `json:"tool_calls"`
					} `json:"message"`
				} `json:"choices"`
				Error *struct {
					Message string `json:"message"`
				} `json:"error"`
			}
			if err := json.Unmarshal(b, &r); err != nil {
				return chatReplyMsg{err: err}
			}
			if r.Error != nil {
				return chatReplyMsg{err: fmt.Errorf("%s", r.Error.Message)}
			}
			if len(r.Choices) == 0 {
				return chatReplyMsg{err: fmt.Errorf("no response")}
			}
			choice := r.Choices[0].Message
			// append assistant message
			assistantMsg := map[string]any{"role": "assistant", "content": choice.Content}
			if len(choice.ToolCalls) > 0 {
				assistantMsg["tool_calls"] = choice.ToolCalls
			}
			msgs = append(msgs, assistantMsg)

			if len(choice.ToolCalls) == 0 {
				return chatReplyMsg{content: choice.Content, toolLog: strings.TrimSpace(toolLog.String())}
			}
			for _, tc := range choice.ToolCalls {
				res := executeTool(tc.Function.Name, tc.Function.Arguments)
				toolLog.WriteString(fmt.Sprintf("%s: %s\n", tc.Function.Name, res))
				msgs = append(msgs, map[string]any{
					"role":         "tool",
					"tool_call_id": tc.ID,
					"content":      res,
				})
			}
		}
		return chatReplyMsg{content: "tool loop limit reached", toolLog: strings.TrimSpace(toolLog.String())}
	}
}

func saveItemCmd(it Item, editingID int) tea.Cmd {
	return func() tea.Msg {
		var saved Item
		var err error
		if editingID == 0 {
			saved, err = addItem(context.Background(), it)
		} else {
			it.ID = editingID
			saved, err = updateItem(context.Background(), it)
		}
		return itemSavedMsg{item: saved, err: err}
	}
}

func deleteItemCmd(id int) tea.Cmd {
	return func() tea.Msg {
		err := deleteItem(context.Background(), id)
		return itemDeletedMsg{err: err}
	}
}

func (m model) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		m.width = msg.Width
		m.height = msg.Height
		return m, nil
	case itemsLoadedMsg:
		if msg.err != nil {
			m.err = msg.err
			m.status = "load error: " + msg.err.Error()
		} else {
			m.items = msg.items
			m.err = nil
			if m.cursor >= len(m.items) {
				m.cursor = 0
			}
			m.status = fmt.Sprintf("loaded %d items", len(m.items))
		}
		return m, nil
	case itemSavedMsg:
		if msg.err != nil {
			m.err = msg.err
			m.status = "save error: " + msg.err.Error()
		} else {
			m.status = fmt.Sprintf("saved id %d", msg.item.ID)
			m.screen = screenList
			m.editingID = 0
			return m, loadItemsCmd
		}
		return m, nil
	case itemDeletedMsg:
		if msg.err != nil {
			m.err = msg.err
			m.status = "delete error: " + msg.err.Error()
		} else {
			m.status = "deleted"
			m.screen = screenList
			return m, loadItemsCmd
		}
		return m, nil
	case settingsLoadedMsg:
		if msg.err == nil && msg.model != "" {
			m.selectedModel = msg.model
		}
		if m.selectedModel == "" && len(m.freeModels) > 0 {
			m.selectedModel = m.freeModels[0].ID
		}
		return m, nil
	case chatLoadedMsg:
		if msg.err == nil {
			m.chatMessages = msg.messages
			m.chatHistory = m.chatHistory[:0]
			for _, cm := range msg.messages {
				if cm.Role == "user" {
					m.chatHistory = append(m.chatHistory, cm.Content)
				}
			}
			m.historyIdx = len(m.chatHistory)
		}
		return m, nil
	case freeModelsLoadedMsg:
		if msg.err != nil {
			m.status = "models error: " + msg.err.Error()
		} else {
			m.freeModels = msg.models
			if m.selectedModel == "" && len(m.freeModels) > 0 {
				m.selectedModel = m.freeModels[0].ID
			}
		}
		return m, nil
	case chatReplyMsg:
		m.chatLoading = false
		if msg.err != nil {
			m.status = "chat error: " + msg.err.Error()
			return m, nil
		}
		assistantMsg := chatMsg{Role: "assistant", Content: msg.content, Model: m.selectedModel}
		m.chatMessages = append(m.chatMessages, assistantMsg)
		_ = insertChatMessage(context.Background(), "assistant", msg.content, m.selectedModel)
		if msg.toolLog != "" {
			m.chatMessages = append(m.chatMessages, chatMsg{Role: "tool", Content: msg.toolLog})
		}
		return m, nil
	case tea.KeyMsg:
		switch m.screen {
		case screenList:
			switch msg.String() {
			case "q", "ctrl+c":
				return m, tea.Quit
			case "up", "k":
				if m.cursor > 0 {
					m.cursor--
				}
			case "down", "j":
				if m.cursor < len(m.items)-1 {
					m.cursor++
				}
			case "a":
				m.resetForm()
				m.editingID = 0
				m.screen = screenForm
				m.titleInput.Focus()
				m.focus = 0
			case "e":
				if len(m.items) > 0 {
					it := m.items[m.cursor]
					m.loadForm(it)
					m.editingID = it.ID
					m.screen = screenForm
					m.titleInput.Focus()
					m.focus = 0
				}
			case "d":
				if len(m.items) > 0 {
					m.screen = screenConfirmDelete
				}
			case "r":
				return m, loadItemsCmd
			case "c":
				m.screen = screenChat
				m.chatInput.Focus()
		}
		case screenConfirmDelete:
			switch msg.String() {
			case "y", "Y":
				if len(m.items) > 0 {
					return m, deleteItemCmd(m.items[m.cursor].ID)
				}
			case "n", "N", "esc":
				m.screen = screenList
			}
		case screenChat:
			switch msg.String() {
			case "esc":
				m.screen = screenList
				m.chatInput.Blur()
			case "ctrl+p":
				m.screen = screenModelPicker
			case "up":
				if len(m.chatHistory) > 0 && m.historyIdx > 0 {
					m.historyIdx--
					m.chatInput.SetValue(m.chatHistory[m.historyIdx])
				}
				return m, nil
			case "down":
				if len(m.chatHistory) > 0 {
					if m.historyIdx < len(m.chatHistory)-1 {
						m.historyIdx++
						m.chatInput.SetValue(m.chatHistory[m.historyIdx])
					} else {
						m.historyIdx = len(m.chatHistory)
						m.chatInput.SetValue("")
					}
				}
				return m, nil
			case "enter":
				if m.chatLoading {
					return m, nil
				}
				text := strings.TrimSpace(m.chatInput.Value())
				if text == "" {
					return m, nil
				}
				if m.selectedModel == "" {
					m.status = "no model selected (press m)"
					return m, nil
				}
				userMsg := chatMsg{Role: "user", Content: text, Model: m.selectedModel}
				m.chatMessages = append(m.chatMessages, userMsg)
				m.chatHistory = append(m.chatHistory, text)
				m.historyIdx = len(m.chatHistory)
				_ = insertChatMessage(context.Background(), "user", text, m.selectedModel)
				m.chatInput.SetValue("")
				m.chatLoading = true
				return m, sendChatCmd(m.selectedModel, m.chatMessages[:len(m.chatMessages)-1], text)
			default:
				var cmd tea.Cmd
				m.chatInput, cmd = m.chatInput.Update(msg)
				return m, cmd
			}
		case screenModelPicker:
			switch msg.String() {
			case "esc":
				m.screen = screenChat
			case "up", "k":
				if m.modelCursor > 0 {
					m.modelCursor--
				}
			case "down", "j":
				if m.modelCursor < len(m.freeModels)-1 {
					m.modelCursor++
				}
			case "enter":
				if len(m.freeModels) > 0 {
					m.selectedModel = m.freeModels[m.modelCursor].ID
					_ = setSetting(context.Background(), "selected_model", m.selectedModel)
					m.status = "model saved: " + m.selectedModel
					m.screen = screenChat
				}
			}
		case screenForm:
			switch msg.String() {
			case "esc":
				m.screen = screenList
				m.editingID = 0
			case "tab":
				m.focus = (m.focus + 1) % 5
				m.updateFocus()
			case "shift+tab":
				m.focus = (m.focus + 4) % 5
				m.updateFocus()
			case "ctrl+s":
				it := Item{
					Title:     strings.TrimSpace(m.titleInput.Value()),
					GithubURL: strings.TrimSpace(m.urlInput.Value()),
					Purpose:   strings.TrimSpace(m.purposeInput.Value()),
					Tags:      splitTags(m.tagsInput.Value()),
					Content:   m.contentInput.Value(),
				}
				if it.Title == "" {
					m.status = "title is required"
					return m, nil
				}
				return m, saveItemCmd(it, m.editingID)
			default:
				var cmd tea.Cmd
				switch m.focus {
				case 0:
					m.titleInput, cmd = m.titleInput.Update(msg)
				case 1:
					m.urlInput, cmd = m.urlInput.Update(msg)
				case 2:
					m.purposeInput, cmd = m.purposeInput.Update(msg)
				case 3:
					m.tagsInput, cmd = m.tagsInput.Update(msg)
				case 4:
					m.contentInput, cmd = m.contentInput.Update(msg)
				}
				return m, cmd
			}
		}
	}
	return m, nil
}

func (m *model) resetForm() {
	m.titleInput.SetValue("")
	m.urlInput.SetValue("")
	m.purposeInput.SetValue("")
	m.tagsInput.SetValue("")
	m.contentInput.SetValue("")
	m.focus = 0
	m.updateFocus()
}

func (m *model) loadForm(it Item) {
	m.titleInput.SetValue(it.Title)
	m.urlInput.SetValue(it.GithubURL)
	m.purposeInput.SetValue(it.Purpose)
	m.tagsInput.SetValue(tagsStr(it.Tags))
	m.contentInput.SetValue(it.Content)
	m.focus = 0
	m.updateFocus()
}

func (m *model) updateFocus() {
	m.titleInput.Blur()
	m.urlInput.Blur()
	m.purposeInput.Blur()
	m.tagsInput.Blur()
	m.contentInput.Blur()
	switch m.focus {
	case 0:
		m.titleInput.Focus()
	case 1:
		m.urlInput.Focus()
	case 2:
		m.purposeInput.Focus()
	case 3:
		m.tagsInput.Focus()
	case 4:
		m.contentInput.Focus()
	}
}

func (m model) View() string {
	if m.width == 0 {
		m.width = 80
	}
	if m.height == 0 {
		m.height = 24
	}

	if m.screen == screenChat || m.screen == screenModelPicker {
		return m.viewChat()
	}

	sidebarWidth := 30
	mainWidth := m.width - sidebarWidth - 1
	if mainWidth < 20 {
		mainWidth = 20
	}

	sidebarStyle := lipgloss.NewStyle().Width(sidebarWidth).Height(m.height).Border(lipgloss.RoundedBorder()).Padding(1)
	mainStyle := lipgloss.NewStyle().Width(mainWidth).Height(m.height).Border(lipgloss.RoundedBorder()).Padding(1)

	sidebar := m.renderSidebar()
	main := m.renderMain(mainWidth)

	layout := lipgloss.JoinHorizontal(lipgloss.Top, sidebarStyle.Render(sidebar), mainStyle.Render(main))
	status := lipgloss.NewStyle().Foreground(lipgloss.Color("241")).Render(m.status)
	if m.err != nil {
		status = lipgloss.NewStyle().Foreground(lipgloss.Color("196")).Render("ERR: " + m.err.Error())
	}
	return layout + "\n" + status
}

func (m model) renderSidebar() string {
	var b strings.Builder
	b.WriteString(lipgloss.NewStyle().Bold(true).Render("Codex Items") + "\n\n")
	if len(m.items) == 0 {
		b.WriteString("(no items)\n")
		return b.String()
	}
	for i, it := range m.items {
		title := it.Title
		if len(title) > 24 {
			title = title[:21] + "..."
		}
		line := fmt.Sprintf("%d. %s", it.ID, title)
		if i == m.cursor {
			line = lipgloss.NewStyle().Background(lipgloss.Color("62")).Foreground(lipgloss.Color("230")).Render("> " + line)
		} else {
			line = "  " + line
		}
		b.WriteString(line + "\n")
	}
	b.WriteString("\n")
	b.WriteString(lipgloss.NewStyle().Faint(true).Render("a add  e edit  d delete\nr refresh  c chat  q quit"))
	return b.String()
}

func (m model) renderMain(width int) string {
	switch m.screen {
	case screenForm:
		return m.renderForm()
	case screenConfirmDelete:
		if len(m.items) == 0 {
			return ""
		}
		it := m.items[m.cursor]
		return fmt.Sprintf("Delete item?\n\nTitle: %s\nID: %d\n\nPress y to confirm, n/esc to cancel.", it.Title, it.ID)
	default:
		if len(m.items) == 0 {
			return "No items.\nPress 'a' to add."
		}
		it := m.items[m.cursor]
		var b strings.Builder
		b.WriteString(lipgloss.NewStyle().Bold(true).Render(it.Title) + "\n\n")
		b.WriteString(fmt.Sprintf("ID: %d\n", it.ID))
		b.WriteString(fmt.Sprintf("GitHub URL: %s\n", it.GithubURL))
		b.WriteString(fmt.Sprintf("Purpose: %s\n", it.Purpose))
		b.WriteString(fmt.Sprintf("Tags: %s\n", tagsStr(it.Tags)))
		b.WriteString(fmt.Sprintf("Created: %s\n", it.CreatedAt.Format(time.RFC3339)))
		b.WriteString(fmt.Sprintf("Updated: %s\n", it.UpdatedAt.Format(time.RFC3339)))
		b.WriteString("\nContent:\n")
		b.WriteString(it.Content)
		return b.String()
	}
}

func (m model) renderForm() string {
	var b strings.Builder
	title := "New Item"
	if m.editingID != 0 {
		title = fmt.Sprintf("Edit Item #%d", m.editingID)
	}
	b.WriteString(lipgloss.NewStyle().Bold(true).Render(title) + "\n\n")

	labels := []string{"Title", "GitHub URL", "Purpose", "Tags", "Content"}
	inputs := []string{
		m.titleInput.View(),
		m.urlInput.View(),
		m.purposeInput.View(),
		m.tagsInput.View(),
		m.contentInput.View(),
	}
	for i, lab := range labels {
		marker := "  "
		if i == m.focus {
			marker = "> "
		}
		b.WriteString(marker + lab + ":\n")
		b.WriteString(inputs[i] + "\n\n")
	}
	b.WriteString(lipgloss.NewStyle().Faint(true).Render("tab/shift+tab move  ctrl+s save  esc cancel"))
	return b.String()
}

func (m model) viewChat() string {
	var b strings.Builder
	b.WriteString(lipgloss.NewStyle().Bold(true).Render("Chat (OpenRouter)") + "\n")
	b.WriteString(fmt.Sprintf("Model: %s  (press m to change, esc to back)\n\n", m.selectedModel))

	if m.screen == screenModelPicker {
		b.WriteString(lipgloss.NewStyle().Bold(true).Render("Select free model:") + "\n")
		for i, md := range m.freeModels {
			line := md.ID
			if md.Name != "" {
				line = md.Name + " (" + md.ID + ")"
			}
			if i == m.modelCursor {
				line = lipgloss.NewStyle().Background(lipgloss.Color("62")).Foreground(lipgloss.Color("230")).Render("> " + line)
			} else {
				line = "  " + line
			}
			b.WriteString(line + "\n")
		}
		if len(m.freeModels) == 0 {
			b.WriteString("(loading or none)\n")
		}
		b.WriteString("\n" + lipgloss.NewStyle().Faint(true).Render("enter select  esc cancel"))
		return b.String()
	}

	// conversation
	maxLines := m.height - 8
	if maxLines < 5 {
		maxLines = 5
	}
	start := 0
	if len(m.chatMessages) > maxLines {
		start = len(m.chatMessages) - maxLines
	}
	for _, cm := range m.chatMessages[start:] {
		role := cm.Role
		label := role
		style := lipgloss.NewStyle()
		if role == "user" {
			style = style.Foreground(lipgloss.Color("39")).Bold(true)
		} else {
			style = style.Foreground(lipgloss.Color("42"))
			if cm.Model != "" {
				label = cm.Model
			}
		}
		b.WriteString(style.Render(label + ":") + " " + cm.Content + "\n\n")
	}
	if m.chatLoading {
		b.WriteString(lipgloss.NewStyle().Faint(true).Render("assistant: thinking...\n"))
	}
	b.WriteString("\n")
	b.WriteString(m.chatInput.View() + "\n")
	b.WriteString(lipgloss.NewStyle().Faint(true).Render("enter send  up/down history  ctrl+p model  esc back"))
	return b.String()
}

func main() {
	loadEnv()

	ctx := context.Background()
	if err := connectDB(ctx); err != nil {
		fmt.Println("DB connect error:", err)
		osExit(1)
	}
	defer conn.Close(ctx)
	if err := initSchema(ctx); err != nil {
		fmt.Println("Schema init error:", err)
		osExit(1)
	}

	p := tea.NewProgram(newModel(), tea.WithAltScreen())
	if _, err := p.Run(); err != nil {
		fmt.Println("error:", err)
		osExit(1)
	}
}

// os helpers to avoid import cycle naming
func osExit(code int) { os.Exit(code) }
