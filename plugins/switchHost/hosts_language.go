package switchHost

// A hosts syntax highlighter for the native code editor, ported from
// SwitchHosts-mygo internal/uiapp/hosts_language.go. Pure Go: no JS grammar.

import (
	"strings"

	"github.com/egoist/mygo/ui/editor"
)

// HostsLanguage builds a hosts highlighter: the first field is an address
// (constant), following fields are hostnames (keywords), comments are comment.
func HostsLanguage() *editor.Language {
	return &editor.Language{
		Name:        "Hosts",
		Extensions:  []string{".hosts"},
		Filenames:   []string{"hosts"},
		LineComment: "#",
		TabSize:     4,
		Tokenizer:   editor.TokenizerFunc(TokenizeHostsLine),
	}
}

// TokenizeHostsLine appends tokens for one line; token End is a byte offset and
// the sequence must cover the whole line.
func TokenizeHostsLine(line string, _ uint64, tokens []editor.Token) ([]editor.Token, uint64) {
	trimmed := strings.TrimLeft(line, " \t")
	if trimmed == "" {
		return append(tokens, editor.Token{End: len(line), Kind: editor.TokenText}), 0
	}
	if strings.Contains(trimmed, "SWITCHHOSTS_CONTENT_") {
		return append(tokens, editor.Token{End: len(line), Kind: editor.TokenMeta}), 0
	}
	if strings.HasPrefix(trimmed, "#") {
		return append(tokens, editor.Token{End: len(line), Kind: editor.TokenComment}), 0
	}
	// Split off a trailing comment starting at the first '#'.
	body := line
	commentAt := -1
	if i := strings.IndexByte(line, '#'); i >= 0 {
		commentAt = i
		body = line[:i]
	}
	// Walk the body's whitespace-separated fields, tagging each.
	field := 0
	i := 0
	for i < len(body) {
		// leading whitespace
		start := i
		for i < len(body) && (body[i] == ' ' || body[i] == '\t') {
			i++
		}
		if i > start {
			tokens = append(tokens, editor.Token{End: i, Kind: editor.TokenText})
		}
		fs := i
		for i < len(body) && body[i] != ' ' && body[i] != '\t' {
			i++
		}
		if i > fs {
			kind := editor.TokenKeyword
			if field == 0 {
				kind = editor.TokenConstant
			}
			tokens = append(tokens, editor.Token{End: i, Kind: kind})
			field++
		}
	}
	if commentAt >= 0 {
		tokens = append(tokens, editor.Token{End: len(line), Kind: editor.TokenComment})
	} else if len(line) > i {
		tokens = append(tokens, editor.Token{End: len(line), Kind: editor.TokenText})
	}
	return tokens, 0
}
