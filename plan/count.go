package plan

import "regexp"

// frPattern matches functional requirement references at the start of a line,
// allowing optional list markers (-, *, whitespace) and optional separators (- or .).
var frPattern = regexp.MustCompile(`(?mi)^[\s\-*]*FR[-.]?\d+`)

// CountFRs counts the number of functional requirement references in the content.
func CountFRs(content []byte) int {
	return len(frPattern.FindAll(content, -1))
}
