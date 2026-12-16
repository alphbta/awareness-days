// Package protocol собирает протокол встречи из расшифровки записи. Содержательные
// разделы дают либо локальная LLM (пакет summarize), либо запасной разбор текста
// по правилам (RuleBased: частотная выжимка и поиск формулировок решений),
// который работает без ИИ. Результат: Markdown
package protocol

import (
	"fmt"
	"sort"
	"strings"
	"time"
	"unicode"
)

type Question struct {
	Author string
	Text   string
}

type Input struct {
	Title       string
	Description string
	StartsAt    time.Time
	Host        string
	Questions   []Question
	Transcript  string
}

const (
	maxSummary   = 7
	maxDecisions = 15
	minWords     = 5
)

var decisionMarkers = []string{
	"решили", "решено", "решение", "договорились", "договорен", "постановили",
	"поручаем", "поручено", "поручаю", "необходимо", "нужно", "надо", "следует",
	"ответственн", "срок", "до конца", "в течение", "назначаем", "назначен", "утвердили",
}

var stopWords = toSet(`это этот эта эти этого этом того тому тем там тут как так что чтобы
когда если или для при про над под без его она они оно мне нас вас вам нам них также очень
который которая которые которое только еще уже вот будет были было есть быть можно такой
такие всех всем все всё свой свои своё между после перед через потом сейчас просто значит
например поэтому однако чтобы хотя пока тоже даже ещё себя тогда`)

type Sections struct {
	Summary   []string
	Decisions []string
	Source    string
}

func Build(in Input) string { return Render(in, RuleBased(in)) }

func RuleBased(in Input) Sections {
	sentences := splitSentences(in.Transcript)
	return Sections{
		Summary:   summarize(sentences, maxSummary),
		Decisions: findDecisions(sentences, maxDecisions),
	}
}

func Render(in Input, s Sections) string {
	var b strings.Builder
	title := strings.TrimSpace(in.Title)
	if title == "" {
		title = "без названия"
	}

	fmt.Fprintf(&b, "# Протокол встречи\n\n")
	fmt.Fprintf(&b, "**Тема:** %s\n\n", title)
	if !in.StartsAt.IsZero() {
		fmt.Fprintf(&b, "**Дата и время:** %s\n\n", in.StartsAt.Local().Format("02.01.2006 15:04 MST"))
	}
	if h := strings.TrimSpace(in.Host); h != "" {
		fmt.Fprintf(&b, "**Ведущий:** %s\n\n", h)
	}

	b.WriteString("## Повестка\n\n")
	if d := strings.TrimSpace(in.Description); d != "" {
		b.WriteString(d + "\n\n")
	} else {
		b.WriteString("Не указана.\n\n")
	}

	b.WriteString("## Краткое содержание\n\n")
	if len(s.Summary) > 0 {
		for _, line := range s.Summary {
			b.WriteString("- " + oneLine(line) + "\n")
		}
	} else {
		b.WriteString("Расшифровка пуста или слишком короткая.\n")
	}

	b.WriteString("\n## Решения и поручения\n\n")
	if len(s.Decisions) > 0 {
		for _, line := range s.Decisions {
			b.WriteString("- " + oneLine(line) + "\n")
		}
	} else {
		b.WriteString("Явных решений в записи не обнаружено.\n")
	}

	if len(in.Questions) > 0 {
		b.WriteString("\n## Вопросы ведущему\n\n")
		for i, q := range in.Questions {
			fmt.Fprintf(&b, "%d. %s: %s\n", i+1, strings.TrimSpace(q.Author), oneLine(q.Text))
		}
	}

	how := "разбором текста по правилам"
	if s.Source != "" {
		how = "моделью " + s.Source
	}
	b.WriteString("\n---\n_Протокол сформирован автоматически по расшифровке записи (" + how +
		") без участия человека. Перед использованием проверьте и при необходимости отредактируйте._\n")
	return b.String()
}

func splitSentences(text string) []string {
	var out []string
	var cur []rune
	flush := func() {
		s := strings.TrimSpace(string(cur))
		cur = cur[:0]
		if len(strings.Fields(s)) >= minWords {
			out = append(out, s)
		}
	}
	for _, r := range text {
		switch r {
		case '.', '!', '?', '…', '\n':
			if r != '\n' {
				cur = append(cur, r)
			}
			flush()
		default:
			cur = append(cur, r)
		}
	}
	flush()
	return out
}

func summarize(sentences []string, n int) []string {
	if len(sentences) == 0 {
		return nil
	}
	freq := map[string]int{}
	tokens := make([][]string, len(sentences))
	for i, s := range sentences {
		tokens[i] = significantWords(s)
		for _, w := range tokens[i] {
			freq[w]++
		}
	}
	type scored struct {
		idx   int
		score float64
	}
	scores := make([]scored, 0, len(sentences))
	for i, ws := range tokens {
		if len(ws) == 0 {
			continue
		}
		sum := 0
		for _, w := range ws {
			sum += freq[w]
		}
		scores = append(scores, scored{i, float64(sum) / float64(len(ws)+8)})
	}
	sort.SliceStable(scores, func(a, b int) bool { return scores[a].score > scores[b].score })
	if len(scores) > n {
		scores = scores[:n]
	}
	idx := make([]int, len(scores))
	for i, s := range scores {
		idx[i] = s.idx
	}
	sort.Ints(idx)
	out := make([]string, len(idx))
	for i, k := range idx {
		out[i] = sentences[k]
	}
	return out
}

func findDecisions(sentences []string, limit int) []string {
	var out []string
	seen := map[string]bool{}
	for _, s := range sentences {
		low := strings.ToLower(s)
		for _, m := range decisionMarkers {
			if strings.Contains(low, m) {
				if !seen[low] {
					seen[low] = true
					out = append(out, s)
				}
				break
			}
		}
		if len(out) == limit {
			break
		}
	}
	return out
}

func significantWords(s string) []string {
	var out []string
	for _, w := range strings.FieldsFunc(strings.ToLower(s), func(r rune) bool {
		return !unicode.IsLetter(r) && !unicode.IsDigit(r)
	}) {
		if len([]rune(w)) >= 4 && !stopWords[w] {
			out = append(out, w)
		}
	}
	return out
}

func oneLine(s string) string { return strings.Join(strings.Fields(s), " ") }

func toSet(words string) map[string]bool {
	m := map[string]bool{}
	for _, w := range strings.Fields(words) {
		m[w] = true
	}
	return m
}
