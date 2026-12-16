// Package summarize составляет содержание протокола встречи с помощью локальной LLM через Ollama
package summarize

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"

	"backend/internal/protocol"
)

const (
	maxSummary   = 10
	maxDecisions = 20
	askTimeout   = 15 * time.Minute
)

type Ollama struct {
	baseURL    string
	model      string
	numCtx     int
	chunkChars int
	http       *http.Client
}

// New baseURL адрес Ollama (http://localhost:11434), model например "qwen2.5:7b",
// numCtx окно контекста в токенах
func New(baseURL, model string, numCtx int) *Ollama {
	if numCtx <= 0 {
		numCtx = 16384
	}
	chunk := numCtx
	if chunk < 2000 {
		chunk = 2000
	}
	return &Ollama{
		baseURL:    strings.TrimRight(baseURL, "/"),
		model:      model,
		numCtx:     numCtx,
		chunkChars: chunk,
		http:       &http.Client{},
	}
}

type part struct {
	Summary   []string `json:"summary"`
	Decisions []string `json:"decisions"`
}

func (o *Ollama) Summarize(ctx context.Context, in protocol.Input) (protocol.Sections, error) {
	text := strings.TrimSpace(in.Transcript)
	if text == "" {
		return protocol.Sections{}, nil
	}

	chunks := splitChunks(text, o.chunkChars)
	parts := make([]part, 0, len(chunks))
	for i, c := range chunks {
		p, err := o.ask(ctx, systemPrompt, chunkPrompt(in, c, i+1, len(chunks)))
		if err != nil {
			return protocol.Sections{}, fmt.Errorf("chunk %d of %d: %w", i+1, len(chunks), err)
		}
		parts = append(parts, p)
	}

	for len(parts) > 1 {
		groups := groupParts(parts, o.chunkChars)
		if len(groups) >= len(parts) {
			break
		}
		next := make([]part, 0, len(groups))
		for _, g := range groups {
			if len(g) == 1 {
				next = append(next, g[0])
				continue
			}
			p, err := o.ask(ctx, systemPrompt, mergePrompt(in, g))
			if err != nil {
				return protocol.Sections{}, fmt.Errorf("merge: %w", err)
			}
			next = append(next, p)
		}
		parts = next
	}
	final := parts[0]
	if len(parts) > 1 {
		final = concat(parts)
	}

	s := protocol.Sections{
		Summary:   clean(final.Summary, maxSummary),
		Decisions: clean(final.Decisions, maxDecisions),
		Source:    o.model,
	}
	if len(s.Summary) == 0 {
		return protocol.Sections{}, errors.New("model returned an empty summary")
	}
	return s, nil
}

const systemPrompt = "Ты помощник, который составляет протокол встречи по расшифровке разговора. " +
	"Пиши по-русски, кратко и по делу. Используй только то, что есть в тексте, ничего не выдумывай. " +
	"Расшифровка получена автоматически и может содержать ошибки распознавания. " +
	"Если решений или поручений в тексте нет, верни пустой список decisions."

func chunkPrompt(in protocol.Input, chunk string, i, n int) string {
	var b strings.Builder
	fmt.Fprintf(&b, "Тема встречи: %s\n", strings.TrimSpace(in.Title))
	if d := strings.TrimSpace(in.Description); d != "" {
		fmt.Fprintf(&b, "Повестка: %s\n", d)
	}
	if n > 1 {
		fmt.Fprintf(&b, "Это часть %d из %d расшифровки.\n", i, n)
	}
	b.WriteString("\nРасшифровка:\n" + chunk + "\n\n")
	b.WriteString("Верни JSON с полями: summary — 3–8 коротких пунктов основного содержания; " +
		"decisions — принятые решения и поручения (кто, что и в какой срок, если это названо).")
	return b.String()
}

func mergePrompt(in protocol.Input, parts []part) string {
	var b strings.Builder
	fmt.Fprintf(&b, "Тема встречи: %s\n\n", strings.TrimSpace(in.Title))
	b.WriteString("Ниже промежуточные конспекты частей одной встречи.\n\n")
	for i, p := range parts {
		fmt.Fprintf(&b, "Часть %d.\nСодержание:\n", i+1)
		for _, s := range p.Summary {
			b.WriteString("- " + s + "\n")
		}
		b.WriteString("Решения и поручения:\n")
		for _, d := range p.Decisions {
			b.WriteString("- " + d + "\n")
		}
		b.WriteString("\n")
	}
	b.WriteString("Объедини их в один итоговый конспект: убери повторы, сохрани все решения и поручения. " +
		"Верни JSON с полями summary (до 8 пунктов) и decisions.")
	return b.String()
}

var outputSchema = map[string]any{
	"type": "object",
	"properties": map[string]any{
		"summary":   map[string]any{"type": "array", "items": map[string]any{"type": "string"}},
		"decisions": map[string]any{"type": "array", "items": map[string]any{"type": "string"}},
	},
	"required": []string{"summary", "decisions"},
}

type chatRequest struct {
	Model    string         `json:"model"`
	Stream   bool           `json:"stream"`
	Format   any            `json:"format"`
	Options  map[string]any `json:"options"`
	Messages []chatMessage  `json:"messages"`
}

type chatMessage struct {
	Role    string `json:"role"`
	Content string `json:"content"`
}

func (o *Ollama) ask(ctx context.Context, system, user string) (part, error) {
	ctx, cancel := context.WithTimeout(ctx, askTimeout)
	defer cancel()

	body, err := json.Marshal(chatRequest{
		Model:   o.model,
		Stream:  false,
		Format:  outputSchema,
		Options: map[string]any{"num_ctx": o.numCtx, "temperature": 0.2},
		Messages: []chatMessage{
			{Role: "system", Content: system},
			{Role: "user", Content: user},
		},
	})
	if err != nil {
		return part{}, err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, o.baseURL+"/api/chat", bytes.NewReader(body))
	if err != nil {
		return part{}, err
	}
	req.Header.Set("Content-Type", "application/json")

	resp, err := o.http.Do(req)
	if err != nil {
		return part{}, fmt.Errorf("ollama request: %w", err)
	}
	defer resp.Body.Close()
	data, err := io.ReadAll(io.LimitReader(resp.Body, 8<<20))
	if err != nil {
		return part{}, fmt.Errorf("ollama response: %w", err)
	}
	if resp.StatusCode != http.StatusOK {
		msg := strings.TrimSpace(string(data))
		if len(msg) > 300 {
			msg = msg[:300]
		}
		return part{}, fmt.Errorf("ollama returned %d: %s", resp.StatusCode, msg)
	}

	var out struct {
		Message chatMessage `json:"message"`
	}
	if err := json.Unmarshal(data, &out); err != nil {
		return part{}, fmt.Errorf("bad ollama response: %w", err)
	}
	return parsePart(out.Message.Content)
}

func parsePart(content string) (part, error) {
	var p part
	content = strings.TrimSpace(content)
	if err := json.Unmarshal([]byte(content), &p); err == nil {
		return p, nil
	}
	if i, j := strings.Index(content, "{"), strings.LastIndex(content, "}"); i >= 0 && j > i {
		if err := json.Unmarshal([]byte(content[i:j+1]), &p); err == nil {
			return p, nil
		}
	}
	return part{}, errors.New("model did not return valid JSON")
}

func clean(items []string, limit int) []string {
	out := make([]string, 0, len(items))
	for _, s := range items {
		s = strings.TrimSpace(strings.TrimLeft(strings.TrimSpace(s), "-•* "))
		if s != "" {
			out = append(out, s)
		}
		if len(out) == limit {
			break
		}
	}
	return out
}

func concat(parts []part) part {
	var out part
	for _, p := range parts {
		out.Summary = append(out.Summary, p.Summary...)
		out.Decisions = append(out.Decisions, p.Decisions...)
	}
	return out
}

func groupParts(parts []part, maxChars int) [][]part {
	var groups [][]part
	var cur []part
	size := 0
	for _, p := range parts {
		n := 0
		for _, s := range p.Summary {
			n += len(s)
		}
		for _, s := range p.Decisions {
			n += len(s)
		}
		if len(cur) > 0 && size+n > maxChars {
			groups = append(groups, cur)
			cur, size = nil, 0
		}
		cur = append(cur, p)
		size += n
	}
	if len(cur) > 0 {
		groups = append(groups, cur)
	}
	return groups
}

func splitChunks(text string, max int) []string {
	runes := []rune(text)
	var chunks []string
	for len(runes) > 0 {
		if len(runes) <= max {
			chunks = append(chunks, strings.TrimSpace(string(runes)))
			break
		}
		cut := max
		for i := max; i > max-max/5 && i > 0; i-- {
			switch runes[i-1] {
			case '.', '!', '?', '…', '\n':
				cut = i
				i = 0
			}
		}
		if c := strings.TrimSpace(string(runes[:cut])); c != "" {
			chunks = append(chunks, c)
		}
		runes = runes[cut:]
	}
	return chunks
}
