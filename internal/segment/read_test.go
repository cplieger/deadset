package segment

import "strings"

// Read decodes one spelled segment, each % and its two digits to the
// byte they name. canonical is false where the spelling is empty, holds a %
// that opens no escape with uppercase digits, decodes to a /, which no segment
// holds, decodes to . or .., which name no file and would lead a reader that
// joins the decoded segments out of its directory, or is not what Spell writes
// for the decoded bytes: such a spelling names no file, and matching, which
// compares spellings as bytes, never meets it.
func Read(set Set, spelled string) (segment string, canonical bool) {
	if spelled == "" {
		return "", false
	}
	var b strings.Builder
	for i := 0; i < len(spelled); i++ {
		if spelled[i] != '%' {
			b.WriteByte(spelled[i])
			continue
		}
		if i+2 >= len(spelled) {
			return "", false
		}
		hi, hiOK := upperHexDigit(spelled[i+1])
		lo, loOK := upperHexDigit(spelled[i+2])
		if !hiOK || !loOK {
			return "", false
		}
		b.WriteByte(hi<<4 | lo)
		i += 2
	}
	segment = b.String()
	if segment == "." || segment == ".." {
		return "", false
	}
	return segment, !strings.Contains(segment, "/") && Spell(set, segment) == spelled
}

// upperHexDigit is the value of c as an uppercase hexadecimal digit, the only
// digits an escape is spelled with.
func upperHexDigit(c byte) (byte, bool) {
	switch {
	case '0' <= c && c <= '9':
		return c - '0', true
	case 'A' <= c && c <= 'F':
		return c - 'A' + 10, true
	}
	return 0, false
}
