package transcribe

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"mime/multipart"
	"net/http"
	"os"
	"path/filepath"
	"strings"
)

type Client struct {
	baseURL  string
	model    string
	language string
	apiKey   string
	http     *http.Client
}

// New baseURL адрес сервера без /v1 (http://localhost:8000), model например:
// "Systran/faster-whisper-small", language код языка ("ru"), apiKey можно не задавать.
func New(baseURL, model, language, apiKey string) *Client {
	return &Client{
		baseURL:  strings.TrimRight(baseURL, "/"),
		model:    model,
		language: language,
		apiKey:   apiKey,
		http:     &http.Client{},
	}
}

func (c *Client) Transcribe(ctx context.Context, path string) (string, error) {
	f, err := os.Open(path)
	if err != nil {
		return "", err
	}
	defer f.Close()
	return c.TranscribeReader(ctx, filepath.Base(path), f)
}

func (c *Client) TranscribeReader(ctx context.Context, name string, file io.Reader) (string, error) {
	pr, pw := io.Pipe()
	defer pr.Close()
	mw := multipart.NewWriter(pw)
	go func() {
		pw.CloseWithError(c.writeForm(mw, file, name))
	}()

	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.baseURL+"/v1/audio/transcriptions", pr)
	if err != nil {
		return "", err
	}
	req.Header.Set("Content-Type", mw.FormDataContentType())
	if c.apiKey != "" {
		req.Header.Set("Authorization", "Bearer "+c.apiKey)
	}

	resp, err := c.http.Do(req)
	if err != nil {
		return "", fmt.Errorf("transcription request: %w", err)
	}
	defer resp.Body.Close()

	body, err := io.ReadAll(io.LimitReader(resp.Body, 64<<20))
	if err != nil {
		return "", fmt.Errorf("read transcription response: %w", err)
	}
	if resp.StatusCode != http.StatusOK {
		snippet := strings.TrimSpace(string(body))
		if len(snippet) > 300 {
			snippet = snippet[:300]
		}
		if resp.StatusCode == http.StatusNotFound {
			return "", fmt.Errorf("transcription server returned 404: %s (модель %q не установлена на сервере? установите: POST %s/v1/models/%s)",
				snippet, c.model, c.baseURL, c.model)
		}
		return "", fmt.Errorf("transcription server returned %d: %s", resp.StatusCode, snippet)
	}
	var out struct {
		Text string `json:"text"`
	}
	if err := json.Unmarshal(body, &out); err != nil {
		return "", fmt.Errorf("bad transcription response: %w", err)
	}
	return strings.TrimSpace(out.Text), nil
}

func (c *Client) writeForm(mw *multipart.Writer, file io.Reader, name string) error {
	for k, v := range map[string]string{
		"model":           c.model,
		"language":        c.language,
		"response_format": "json",
	} {
		if v == "" {
			continue
		}
		if err := mw.WriteField(k, v); err != nil {
			return err
		}
	}
	part, err := mw.CreateFormFile("file", name)
	if err != nil {
		return err
	}
	if _, err := io.Copy(part, file); err != nil {
		return err
	}
	return mw.Close()
}
