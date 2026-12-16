package materials

import (
	"context"
	"fmt"
	"io"
	"log"
	"path"
	"strings"

	"backend/internal/protocol"
)

type Transcriber interface {
	TranscribeReader(ctx context.Context, name string, r io.Reader) (string, error)
}

type Summarizer interface {
	Summarize(ctx context.Context, in protocol.Input) (protocol.Sections, error)
}

type Files interface {
	OpenRecording(ctx context.Context, key string) (io.ReadCloser, error)
	PutTranscript(ctx context.Context, key, text string) error
	PutProtocol(ctx context.Context, key, text string) error
}

type Output struct {
	TranscriptKey string
	ProtocolKey   string
}

func TranscriptKeyFor(recKey string) string {
	return strings.TrimSuffix(recKey, path.Ext(recKey)) + ".txt"
}

func ProtocolKeyFor(recKey string) string {
	return strings.TrimSuffix(recKey, path.Ext(recKey)) + ".md"
}

func Process(ctx context.Context, files Files, tr Transcriber, sum Summarizer, recKey string, in protocol.Input) (Output, error) {
	rec, err := files.OpenRecording(ctx, recKey)
	if err != nil {
		return Output{}, fmt.Errorf("open recording: %w", err)
	}
	text, err := tr.TranscribeReader(ctx, path.Base(recKey), rec)
	rec.Close()
	if err != nil {
		return Output{}, fmt.Errorf("transcribe: %w", err)
	}

	out := Output{TranscriptKey: TranscriptKeyFor(recKey), ProtocolKey: ProtocolKeyFor(recKey)}
	if err := files.PutTranscript(ctx, out.TranscriptKey, text); err != nil {
		return Output{}, fmt.Errorf("save transcript: %w", err)
	}

	in.Transcript = text
	sections := protocol.RuleBased(in)
	if sum != nil {
		if s, err := sum.Summarize(ctx, in); err != nil {
			log.Printf("materials: LLM summary failed, using rules: %v", err)
		} else {
			sections = s
		}
	}
	if err := files.PutProtocol(ctx, out.ProtocolKey, protocol.Render(in, sections)); err != nil {
		return Output{}, fmt.Errorf("save protocol: %w", err)
	}
	return out, nil
}
