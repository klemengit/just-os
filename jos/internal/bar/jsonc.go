package bar

import (
	"bytes"
	"encoding/json"
	"errors"
	"slices"
	"strings"
)

// The bar's config is JSONC: comments and trailing commas. It is edited in
// place, so everything the tool does not change stays byte for byte.

// clean blanks comments and trailing commas with spaces. The result has the
// same length, so an offset in it is the same offset in src.
func clean(src []byte) ([]byte, error) {
	out := bytes.Clone(src)
	blank := func(from, to int) {
		for i := from; i < to; i++ {
			if out[i] != '\n' {
				out[i] = ' '
			}
		}
	}
	for i := 0; i < len(out); i++ {
		switch {
		case out[i] == '"':
			i = stringEnd(out, i)
		case bytes.HasPrefix(out[i:], []byte("//")) || bytes.HasPrefix(out[i:], []byte("/*")):
			j := skip(out, i)
			if j < 0 {
				return nil, errors.New("a /* comment is not closed")
			}
			blank(i, j)
			i = j - 1
		}
	}
	for i := 0; i < len(out); i++ {
		switch out[i] {
		case '"':
			i = stringEnd(out, i)
		case ',':
			if j := skip(out, i+1); j < len(out) && (out[j] == '}' || out[j] == ']') {
				out[i] = ' '
			}
		}
	}
	return out, nil
}

// stringEnd returns the index of the quote that closes the string opened at i.
func stringEnd(s []byte, i int) int {
	for i++; i < len(s); i++ {
		switch s[i] {
		case '\\':
			i++
		case '"':
			return i
		}
	}
	return len(s)
}

// skip returns the first index from i that is not white space or a comment,
// or -1 for an unclosed comment.
func skip(s []byte, i int) int {
	for i < len(s) {
		switch {
		case s[i] == ' ' || s[i] == '\t' || s[i] == '\n' || s[i] == '\r':
			i++
		case bytes.HasPrefix(s[i:], []byte("//")):
			n := bytes.IndexByte(s[i:], '\n')
			if n < 0 {
				return len(s)
			}
			i += n
		case bytes.HasPrefix(s[i:], []byte("/*")):
			n := bytes.Index(s[i+2:], []byte("*/"))
			if n < 0 {
				return -1
			}
			i += n + 4
		default:
			return i
		}
	}
	return i
}

// member is one "key": value of an object, as offsets into the source.
type member struct {
	key                string
	keyStart, valStart int
	valEnd             int
}

// members reads the object that src holds. Anything else is an error.
func members(src []byte) ([]member, error) {
	c, err := clean(src)
	if err != nil {
		return nil, err
	}
	var obj map[string]json.RawMessage
	if err := json.Unmarshal(c, &obj); err != nil {
		var se *json.SyntaxError
		if errors.As(err, &se) {
			line := 1 + bytes.Count(c[:min(int(se.Offset), len(c))], []byte("\n"))
			return nil, errors.New("line " + itoa(line) + ": " + se.Error())
		}
		return nil, errors.New("not one { } object")
	}
	if obj == nil {
		return nil, errors.New("not one { } object")
	}
	dec := json.NewDecoder(bytes.NewReader(c))
	if _, err := dec.Token(); err != nil {
		return nil, err
	}
	var out []member
	for dec.More() {
		before := int(dec.InputOffset())
		tok, err := dec.Token()
		if err != nil {
			return nil, err
		}
		key, _ := tok.(string)
		var raw json.RawMessage
		if err := dec.Decode(&raw); err != nil {
			return nil, err
		}
		end := int(dec.InputOffset())
		m := member{key: key, keyStart: before + bytes.IndexByte(c[before:], '"'),
			valStart: end - len(raw), valEnd: end}
		out = append(out, m)
	}
	return out, nil
}

// find returns the index of the last member named key (the one that counts).
func find(ms []member, key string) int {
	for i := len(ms) - 1; i >= 0; i-- {
		if ms[i].key == key {
			return i
		}
	}
	return -1
}

// value decodes the member named key into v; false when it is not there.
func value(src []byte, ms []member, key string, v any) (bool, error) {
	i := find(ms, key)
	if i < 0 {
		return false, nil
	}
	c, err := clean(src[ms[i].valStart:ms[i].valEnd])
	if err != nil {
		return true, err
	}
	return true, json.Unmarshal(c, v)
}

// encode is json.Marshal that leaves <, > and & readable.
func encode(v any) string {
	var b bytes.Buffer
	e := json.NewEncoder(&b)
	e.SetEscapeHTML(false)
	e.Encode(v)
	return strings.TrimSuffix(b.String(), "\n")
}

func splice(src []byte, from, to int, s string) []byte {
	return slices.Concat(src[:from], []byte(s), src[to:])
}

// lineIndent returns the white space before i, and false when something else
// stands before i on its line.
func lineIndent(src []byte, i int) (string, bool) {
	start := bytes.LastIndexByte(src[:i], '\n') + 1
	s := string(src[start:i])
	return s, strings.TrimSpace(s) == ""
}

// setMember replaces the value of key, or adds the member first in the object.
func setMember(src []byte, key, val string) ([]byte, error) {
	ms, err := members(src)
	if err != nil {
		return nil, err
	}
	if i := find(ms, key); i >= 0 {
		return splice(src, ms[i].valStart, ms[i].valEnd, val), nil
	}
	entry := encode(key) + ": " + val
	at := skip(src, 0) + 1
	multi := bytes.ContainsRune(src, '\n')
	indent := "  "
	if len(ms) > 0 {
		if s, ok := lineIndent(src, ms[0].keyStart); ok && multi {
			indent = s
		}
	}
	switch {
	case len(ms) == 0:
		return splice(src, at, at, "\n"+indent+entry+"\n"), nil
	case multi:
		return splice(src, at, at, "\n"+indent+entry+","), nil
	}
	return splice(src, at, at, " "+entry+","), nil
}

// list writes a module list in the style of the value it replaces: one line,
// or one name per line. Comments inside the old list are kept.
func list(src []byte, key string, names []string) (string, error) {
	ms, err := members(src)
	if err != nil {
		return "", err
	}
	q := make([]string, len(names))
	for i, n := range names {
		q[i] = encode(n)
	}
	i := find(ms, key)
	var old []byte
	if i >= 0 {
		old = src[ms[i].valStart:ms[i].valEnd]
	}
	if !bytes.ContainsRune(old, '\n') {
		return "[" + strings.Join(q, ", ") + "]", nil
	}
	outer, _ := lineIndent(src, ms[i].keyStart)
	in := outer + "  "
	s := "["
	for _, c := range comments(old) {
		s += "\n" + in + c
	}
	for i, n := range q {
		if i < len(q)-1 {
			n += ","
		}
		s += "\n" + in + n
	}
	return s + "\n" + outer + "]", nil
}

// comments returns the comments of a piece of JSONC.
func comments(src []byte) []string {
	var out []string
	for i := 0; i < len(src); i++ {
		switch {
		case src[i] == '"':
			i = stringEnd(src, i)
		case bytes.HasPrefix(src[i:], []byte("//")):
			n := bytes.IndexByte(src[i:], '\n')
			if n < 0 {
				n = len(src) - i
			}
			out = append(out, strings.TrimSpace(string(src[i:i+n])))
			i += n
		case bytes.HasPrefix(src[i:], []byte("/*")):
			if n := bytes.Index(src[i+2:], []byte("*/")); n >= 0 {
				out = append(out, string(src[i:i+n+4]))
				i += n + 3
			}
		}
	}
	return out
}
