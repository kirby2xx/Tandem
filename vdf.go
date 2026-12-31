package main

import (
	"bytes"
	"encoding/binary"
	"errors"
	"fmt"
	"strings"
)

// node is a parsed Valve KeyValues tree. Keys are lower-cased; values are
// either string, uint32, uint64 or node.
type node map[string]any

func (n node) child(path ...string) node {
	cur := n
	for _, p := range path {
		next, ok := cur[strings.ToLower(p)].(node)
		if !ok {
			return nil
		}
		cur = next
	}
	return cur
}

func (n node) str(key string) string {
	switch v := n[strings.ToLower(key)].(type) {
	case string:
		return v
	case uint32:
		return fmt.Sprint(v)
	case uint64:
		return fmt.Sprint(v)
	}
	return ""
}

// parseTextVDF reads the text KeyValues format used by .acf and .vdf files.
func parseTextVDF(src []byte) (node, error) {
	p := &textVDF{s: src}
	n, err := p.body(0)
	if err != nil {
		return nil, err
	}
	return n, nil
}

type textVDF struct {
	s []byte
	i int
}

func (p *textVDF) token() (string, byte) {
	for p.i < len(p.s) {
		c := p.s[p.i]
		switch {
		case c == ' ' || c == '\t' || c == '\r' || c == '\n' || c == 0xEF || c == 0xBB || c == 0xBF:
			p.i++
		case c == '/' && p.i+1 < len(p.s) && p.s[p.i+1] == '/':
			for p.i < len(p.s) && p.s[p.i] != '\n' {
				p.i++
			}
		case c == '{' || c == '}':
			p.i++
			return "", c
		case c == '"':
			p.i++
			var b strings.Builder
			for p.i < len(p.s) && p.s[p.i] != '"' {
				if p.s[p.i] == '\\' && p.i+1 < len(p.s) {
					p.i++
					switch p.s[p.i] {
					case 'n':
						b.WriteByte('\n')
					case 't':
						b.WriteByte('\t')
					default:
						b.WriteByte(p.s[p.i])
					}
				} else {
					b.WriteByte(p.s[p.i])
				}
				p.i++
			}
			p.i++
			return b.String(), 's'
		default:
			start := p.i
			for p.i < len(p.s) && !strings.ContainsRune(" \t\r\n{}\"", rune(p.s[p.i])) {
				p.i++
			}
			return string(p.s[start:p.i]), 's'
		}
	}
	return "", 0
}

func (p *textVDF) body(depth int) (node, error) {
	if depth > 64 {
		return nil, errors.New("vdf: nested too deeply")
	}
	out := node{}
	for {
		key, k := p.token()
		if k == 0 {
			if depth > 0 {
				return nil, errors.New("vdf: unexpected end of file")
			}
			return out, nil
		}
		if k == '}' {
			return out, nil
		}
		if k != 's' {
			return nil, errors.New("vdf: expected a key")
		}
		val, v := p.token()
		switch v {
		case 's':
			out[strings.ToLower(key)] = val
		case '{':
			c, err := p.body(depth + 1)
			if err != nil {
				return nil, err
			}
			out[strings.ToLower(key)] = c
		default:
			return nil, errors.New("vdf: expected a value")
		}
	}
}

var errShort = errors.New("vdf: truncated binary data")

// parseBinaryVDF reads the binary KeyValues format. When keys is non-nil, key
// names are indexes into it (the layout used by Steam's appinfo cache).
func parseBinaryVDF(b []byte, pos int, keys []string, depth int) (node, int, error) {
	if depth > 64 {
		return nil, pos, errors.New("vdf: nested too deeply")
	}
	out := node{}
	cstr := func() (string, bool) {
		if pos > len(b) {
			return "", false
		}
		e := bytes.IndexByte(b[pos:], 0)
		if e < 0 {
			return "", false
		}
		s := string(b[pos : pos+e])
		pos += e + 1
		return s, true
	}
	for {
		if pos >= len(b) {
			return nil, pos, errShort
		}
		t := b[pos]
		pos++
		if t == 8 {
			return out, pos, nil
		}
		var key string
		if keys == nil {
			s, ok := cstr()
			if !ok {
				return nil, pos, errShort
			}
			key = s
		} else {
			if pos+4 > len(b) {
				return nil, pos, errShort
			}
			i := binary.LittleEndian.Uint32(b[pos:])
			pos += 4
			if int64(i) >= int64(len(keys)) {
				return nil, pos, errors.New("vdf: bad key index")
			}
			key = keys[i]
		}
		key = strings.ToLower(key)
		switch t {
		case 0:
			c, np, err := parseBinaryVDF(b, pos, keys, depth+1)
			if err != nil {
				return nil, np, err
			}
			out[key], pos = c, np
		case 1:
			s, ok := cstr()
			if !ok {
				return nil, pos, errShort
			}
			out[key] = s
		case 2, 3, 4, 6:
			if pos+4 > len(b) {
				return nil, pos, errShort
			}
			out[key] = binary.LittleEndian.Uint32(b[pos:])
			pos += 4
		case 7, 10:
			if pos+8 > len(b) {
				return nil, pos, errShort
			}
			out[key] = binary.LittleEndian.Uint64(b[pos:])
			pos += 8
		default:
			return nil, pos, fmt.Errorf("vdf: unknown type %d", t)
		}
	}
}
