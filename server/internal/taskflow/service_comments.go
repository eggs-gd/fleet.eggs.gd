package taskflow

import (
	"strings"
)

func transitionComment(meta TransitionMeta) string {
	parts := make([]string, 0, 2)
	if text := strings.TrimSpace(meta.Comment); text != "" {
		parts = append(parts, text)
	}
	if reason := strings.TrimSpace(meta.Reason); reason != "" {
		parts = append(parts, "Reason: "+reason)
	}
	if len(parts) == 0 {
		return ""
	}
	comment := strings.Join(parts, "\n\n")
	if actor := strings.TrimSpace(meta.Actor); actor != "" {
		comment = "[" + actor + "] " + comment
	}
	return comment
}

func formatExecutionComment(result ExecutionResult) string {
	var b strings.Builder
	b.WriteString("Execution outcome: `" + string(result.Outcome) + "`")
	writeTrimmed(&b, "\nAgent: `", result.Agent, "`")
	writeTrimmed(&b, "\nExecution ID: `", result.ExecutionID, "`")
	writeTrimmed(&b, "\n\n", result.Summary, "")
	writeTrimmed(&b, "\n\nQuestion: ", result.Question, "")
	writeTrimmed(&b, "\n\nError: ", result.Error, "")
	writeBulletList(&b, "Artifacts", result.Artifacts)
	writeBulletList(&b, "Tests", result.Tests)
	return b.String()
}

// writeTrimmed writes prefix, the trimmed text and suffix, or nothing when the
// text is blank.
func writeTrimmed(b *strings.Builder, prefix string, text string, suffix string) {
	if text = strings.TrimSpace(text); text != "" {
		b.WriteString(prefix + text + suffix)
	}
}

// writeBulletList writes a titled list of code-quoted items; a title with no
// items is not written.
func writeBulletList(b *strings.Builder, title string, items []string) {
	if len(items) == 0 {
		return
	}
	b.WriteString("\n\n" + title + ":")
	for _, item := range items {
		if item = strings.TrimSpace(item); item != "" {
			b.WriteString("\n- `" + item + "`")
		}
	}
}
