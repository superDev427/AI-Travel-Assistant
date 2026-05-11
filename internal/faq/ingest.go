// Package faq embeds the canonical FAQ markdown and exposes an Ingest helper
// that loads it into the database.
//
// The FAQ PDF was converted to markdown once, by hand, and checked in as
// `data/faq.md`. Parsing happens at boot, not in any request path. Ingest is
// idempotent — chunks are keyed by a SHA-256 of `section|question|answer`, so
// re-running with the same file is a no-op and edits re-ingest cleanly.
package faq

import (
	"bufio"
	"context"
	_ "embed"
	"fmt"
	"strings"
)

//go:embed data/faq.md
var corpus string

// Repo is the subset of FAQRepo that Ingest needs.
type Repo interface {
	UpsertChunk(ctx context.Context, section, question, answer string) error
	Count(ctx context.Context) (int, error)
}

// Ingest parses the embedded faq.md and upserts each Q/A as a chunk.
// Returns the number of chunks ingested.
func Ingest(ctx context.Context, repo Repo) (int, error) {
	return ingestFromString(ctx, repo, corpus)
}

// Corpus exposes the raw markdown — useful for tests that want to assert on it.
func Corpus() string { return corpus }

// ingestFromString is the testable variant.
func ingestFromString(ctx context.Context, repo Repo, md string) (int, error) {
	chunks, err := parseMarkdown(md)
	if err != nil {
		return 0, err
	}
	for _, c := range chunks {
		if err := repo.UpsertChunk(ctx, c.section, c.question, c.answer); err != nil {
			return 0, fmt.Errorf("upsert chunk %q: %w", c.question, err)
		}
	}
	return len(chunks), nil
}

type rawChunk struct {
	section  string
	question string
	answer   string
}

// parseMarkdown extracts (section, question, answer) tuples from the corpus.
// Format expected:
//
//	## <Section>
//	### Q: <question text>
//	A: <answer paragraph(s) until the next ### or ##>
func parseMarkdown(md string) ([]rawChunk, error) {
	var (
		chunks      []rawChunk
		section     string
		question    string
		answerBuf   []string
		inAnswer    bool
	)
	flush := func() {
		if question == "" {
			return
		}
		ans := strings.TrimSpace(strings.Join(answerBuf, " "))
		ans = collapseSpaces(ans)
		if ans == "" {
			return
		}
		chunks = append(chunks, rawChunk{section: section, question: question, answer: ans})
		question = ""
		answerBuf = answerBuf[:0]
		inAnswer = false
	}

	sc := bufio.NewScanner(strings.NewReader(md))
	sc.Buffer(make([]byte, 0, 64*1024), 1024*1024)
	for sc.Scan() {
		line := sc.Text()
		trim := strings.TrimSpace(line)

		switch {
		case strings.HasPrefix(trim, "## ") && !strings.HasPrefix(trim, "### "):
			flush()
			section = strings.TrimSpace(strings.TrimPrefix(trim, "## "))
		case strings.HasPrefix(trim, "### Q:"):
			flush()
			question = strings.TrimSpace(strings.TrimPrefix(trim, "### Q:"))
			inAnswer = false
		case strings.HasPrefix(trim, "A:") && question != "":
			inAnswer = true
			answerBuf = append(answerBuf, strings.TrimSpace(strings.TrimPrefix(trim, "A:")))
		case strings.HasPrefix(trim, "### "):
			flush()
		case inAnswer && trim != "":
			answerBuf = append(answerBuf, trim)
		}
	}
	flush()
	if err := sc.Err(); err != nil {
		return nil, err
	}
	return chunks, nil
}

func collapseSpaces(s string) string {
	var b strings.Builder
	b.Grow(len(s))
	prevSpace := false
	for _, r := range s {
		if r == ' ' || r == '\t' || r == '\n' {
			if !prevSpace {
				b.WriteByte(' ')
			}
			prevSpace = true
			continue
		}
		prevSpace = false
		b.WriteRune(r)
	}
	return strings.TrimSpace(b.String())
}
