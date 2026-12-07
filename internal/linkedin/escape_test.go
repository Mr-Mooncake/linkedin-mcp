package linkedin

import "testing"

func TestEscapeText(t *testing.T) {
	tests := []struct {
		name string
		in   string
		want string
	}{
		{"plain text is unchanged", "Hello, world! It's 5pm: time to ship.", "Hello, world! It's 5pm: time to ship."},
		{"empty", "", ""},
		{"newlines are kept", "line one\n\nline two", "line one\n\nline two"},
		{"non-ASCII is kept", "café ☕ 日本語 🚀", "café ☕ 日本語 🚀"},

		{"parentheses", "Lem-In (a Go project)", `Lem-In \(a Go project\)`},
		{"square brackets", "see [docs]", `see \[docs\]`},
		{"curly braces", "map{}", `map\{\}`},
		{"angle brackets", "a < b > c", `a \< b \> c`},
		{"pipe", "ls | grep go", `ls \| grep go`},
		{"at sign", "mail me @ work, or ping @someone", `mail me \@ work, or ping \@someone`},
		{"tilde", "~/code", `\~/code`},
		{"underscore", "snake_case_name", `snake\_case\_name`},
		{"asterisk bullets", "* one\n* two", "\\* one\n\\* two"},
		{"backslash", `C:\temp`, `C:\\temp`},
		{"already escaped text is escaped again", `\(`, `\\\(`},
		{"every reserved character", `|{}@[]()<>#\*_~`, `\|\{\}\@\[\]\(\)\<\>\#\\\*\_\~`},

		{"hashtag is kept", "Built with #golang", "Built with #golang"},
		{"hashtag at start", "#golang rocks", "#golang rocks"},
		{"several hashtags", "#go #mcp #100DaysOfCode", "#go #mcp #100DaysOfCode"},
		{"hashtag after newline", "done\n#golang", "done\n#golang"},
		{"hashtag in parentheses", "(#golang)", `\(#golang\)`},
		{"hashtag stops at punctuation", "#golang, #mcp.", "#golang, #mcp."},
		{"hashtag stops at underscore", "#my_tag", `#my\_tag`},
		{"non-ASCII hashtag", "#café", "#café"},
		{"lone hash", "issue # 5", `issue \# 5`},
		{"hash at end", "we are #", `we are \#`},
		{"hash after a word", "C# and F#", `C\# and F\#`},
		{"hash inside a word", "a#b", `a\#b`},
		{"double hash", "##heading", `\#\#heading`},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := EscapeText(tt.in); got != tt.want {
				t.Errorf("EscapeText(%q)\n got %q\nwant %q", tt.in, got, tt.want)
			}
		})
	}
}
