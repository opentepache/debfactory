package cargolock

import (
	"fmt"
	"strconv"
	"strings"
	"unicode/utf8"
)

// rawValue es un escalar de TOML que no es cadena (entero, flotante,
// booleano o fecha), guardado tal como aparece.
type rawValue string

// table es una tabla de TOML: claves -> string, rawValue, []any o table.
type table map[string]any

// parseTOML lee el subconjunto de TOML 1.0 que usan Cargo.lock, Cargo.toml y
// .cargo/config.toml (research D3): tablas, arreglos de tablas, claves
// simples, entre comillas y con puntos, cadenas (básicas, literales y de
// varias líneas), arreglos, tablas en línea y escalares. Lo que no entiende
// es un error, nunca una suposición.
func parseTOML(data []byte) (table, error) {
	if !utf8.Valid(data) {
		return nil, fmt.Errorf("toml: no es UTF-8")
	}
	p := &tomlParser{s: strings.ReplaceAll(string(data), "\r\n", "\n"), line: 1}
	root := table{}
	cur := root
	for {
		p.skipBlank()
		if p.eof() {
			return root, nil
		}
		var err error
		switch {
		case strings.HasPrefix(p.rest(), "[["):
			p.i += 2
			cur, err = p.header(root, true)
		case p.peek() == '[':
			p.i++
			cur, err = p.header(root, false)
		default:
			err = p.keyValue(cur)
		}
		if err != nil {
			return nil, err
		}
		if err := p.endOfLine(); err != nil {
			return nil, err
		}
	}
}

type tomlParser struct {
	s    string
	i    int
	line int
}

func (p *tomlParser) eof() bool    { return p.i >= len(p.s) }
func (p *tomlParser) rest() string { return p.s[p.i:] }
func (p *tomlParser) peek() byte {
	if p.eof() {
		return 0
	}
	return p.s[p.i]
}

func (p *tomlParser) errf(format string, args ...any) error {
	return fmt.Errorf("toml: línea %d: %s", p.line, fmt.Sprintf(format, args...))
}

// skipSpace salta espacios y tabuladores.
func (p *tomlParser) skipSpace() {
	for !p.eof() && (p.peek() == ' ' || p.peek() == '\t') {
		p.i++
	}
}

// skipComment salta un comentario hasta el fin de línea (sin consumirlo).
func (p *tomlParser) skipComment() {
	if p.peek() == '#' {
		for !p.eof() && p.peek() != '\n' {
			p.i++
		}
	}
}

// skipBlank salta espacios, comentarios y saltos de línea.
func (p *tomlParser) skipBlank() {
	for !p.eof() {
		p.skipSpace()
		p.skipComment()
		if p.peek() != '\n' {
			return
		}
		p.i++
		p.line++
	}
}

func (p *tomlParser) endOfLine() error {
	p.skipSpace()
	p.skipComment()
	if p.eof() {
		return nil
	}
	if p.peek() != '\n' {
		return p.errf("se esperaba fin de línea, hay %q", p.peek())
	}
	p.i++
	p.line++
	return nil
}

// header lee el nombre de [tabla] o [[arreglo]] y devuelve la tabla actual.
func (p *tomlParser) header(root table, array bool) (table, error) {
	p.skipSpace()
	keys, err := p.key()
	if err != nil {
		return nil, err
	}
	p.skipSpace()
	closing := "]"
	if array {
		closing = "]]"
	}
	if !strings.HasPrefix(p.rest(), closing) {
		return nil, p.errf("encabezado sin cerrar")
	}
	p.i += len(closing)
	parent := root
	for _, k := range keys[:len(keys)-1] {
		if parent, err = p.descend(parent, k); err != nil {
			return nil, err
		}
	}
	last := keys[len(keys)-1]
	if array {
		t := table{}
		switch v := parent[last].(type) {
		case nil:
			parent[last] = []any{t}
		case []any:
			parent[last] = append(v, t)
		default:
			return nil, p.errf("%q no es un arreglo de tablas", last)
		}
		return t, nil
	}
	switch v := parent[last].(type) {
	case nil:
		t := table{}
		parent[last] = t
		return t, nil
	case table:
		return v, nil
	}
	return nil, p.errf("%q no es una tabla", last)
}

// descend entra en la tabla k de t (la crea si falta; en un arreglo de
// tablas, la última).
func (p *tomlParser) descend(t table, k string) (table, error) {
	switch v := t[k].(type) {
	case nil:
		n := table{}
		t[k] = n
		return n, nil
	case table:
		return v, nil
	case []any:
		if len(v) > 0 {
			if last, ok := v[len(v)-1].(table); ok {
				return last, nil
			}
		}
	}
	return nil, p.errf("%q no es una tabla", k)
}

// keyValue lee clave = valor en t.
func (p *tomlParser) keyValue(t table) error {
	keys, err := p.key()
	if err != nil {
		return err
	}
	p.skipSpace()
	if p.peek() != '=' {
		return p.errf("se esperaba = tras la clave %q", strings.Join(keys, "."))
	}
	p.i++
	p.skipSpace()
	v, err := p.value()
	if err != nil {
		return err
	}
	for _, k := range keys[:len(keys)-1] {
		if t, err = p.descend(t, k); err != nil {
			return err
		}
	}
	last := keys[len(keys)-1]
	if _, dup := t[last]; dup {
		return p.errf("clave %q repetida", strings.Join(keys, "."))
	}
	t[last] = v
	return nil
}

// key lee una clave con puntos.
func (p *tomlParser) key() ([]string, error) {
	var keys []string
	for {
		p.skipSpace()
		var k string
		switch p.peek() {
		case '"':
			p.i++
			s, err := p.basicString()
			if err != nil {
				return nil, err
			}
			k = s
		case '\'':
			p.i++
			s, err := p.literalString()
			if err != nil {
				return nil, err
			}
			k = s
		default:
			start := p.i
			for !p.eof() && isBareKey(p.peek()) {
				p.i++
			}
			if p.i == start {
				return nil, p.errf("clave vacía o inválida")
			}
			k = p.s[start:p.i]
		}
		keys = append(keys, k)
		p.skipSpace()
		if p.peek() != '.' {
			return keys, nil
		}
		p.i++
	}
}

func isBareKey(c byte) bool {
	return c >= 'A' && c <= 'Z' || c >= 'a' && c <= 'z' || c >= '0' && c <= '9' || c == '_' || c == '-'
}

// value lee un valor.
func (p *tomlParser) value() (any, error) {
	switch {
	case strings.HasPrefix(p.rest(), `"""`):
		p.i += 3
		return p.multiString(`"""`, true)
	case strings.HasPrefix(p.rest(), "'''"):
		p.i += 3
		return p.multiString("'''", false)
	case p.peek() == '"':
		p.i++
		return p.basicString()
	case p.peek() == '\'':
		p.i++
		return p.literalString()
	case p.peek() == '[':
		p.i++
		return p.array()
	case p.peek() == '{':
		p.i++
		return p.inlineTable()
	}
	start := p.i
	for !p.eof() {
		c := p.peek()
		if c == ',' || c == ']' || c == '}' || c == '#' || c == '\n' || c == ' ' || c == '\t' {
			break
		}
		p.i++
	}
	if p.i == start {
		return nil, p.errf("falta el valor")
	}
	return rawValue(p.s[start:p.i]), nil
}

func (p *tomlParser) basicString() (string, error) {
	var b strings.Builder
	for {
		if p.eof() || p.peek() == '\n' {
			return "", p.errf("cadena sin cerrar")
		}
		c := p.peek()
		p.i++
		switch c {
		case '"':
			return b.String(), nil
		case '\\':
			if err := p.escape(&b); err != nil {
				return "", err
			}
		default:
			b.WriteByte(c)
		}
	}
}

func (p *tomlParser) escape(b *strings.Builder) error {
	if p.eof() {
		return p.errf("escape incompleto")
	}
	c := p.peek()
	p.i++
	switch c {
	case '"', '\\':
		b.WriteByte(c)
	case 'n':
		b.WriteByte('\n')
	case 't':
		b.WriteByte('\t')
	case 'r':
		b.WriteByte('\r')
	case 'b':
		b.WriteByte('\b')
	case 'f':
		b.WriteByte('\f')
	case 'u', 'U':
		n := 4
		if c == 'U' {
			n = 8
		}
		if p.i+n > len(p.s) {
			return p.errf("escape \\%c incompleto", c)
		}
		r, err := strconv.ParseUint(p.s[p.i:p.i+n], 16, 32)
		// TOML solo admite valores escalares de Unicode: ni mayores que
		// U+10FFFF ni sustitutos.
		if err != nil || r > utf8.MaxRune || !utf8.ValidRune(rune(r)) {
			return p.errf("escape \\%c inválido", c)
		}
		p.i += n
		b.WriteRune(rune(r))
	default:
		return p.errf("escape \\%c desconocido", c)
	}
	return nil
}

func (p *tomlParser) literalString() (string, error) {
	start := p.i
	for !p.eof() && p.peek() != '\'' {
		if p.peek() == '\n' {
			return "", p.errf("cadena sin cerrar")
		}
		p.i++
	}
	if p.eof() {
		return "", p.errf("cadena sin cerrar")
	}
	s := p.s[start:p.i]
	p.i++
	return s, nil
}

// multiString lee una cadena de varias líneas hasta delim.
func (p *tomlParser) multiString(delim string, escapes bool) (string, error) {
	if p.peek() == '\n' { // el primer salto de línea no cuenta
		p.i++
		p.line++
	}
	var b strings.Builder
	for {
		if p.eof() {
			return "", p.errf("cadena de varias líneas sin cerrar")
		}
		if strings.HasPrefix(p.rest(), delim) {
			p.i += len(delim)
			// Hasta dos comillas más pertenecen a la cadena.
			for k := 0; k < 2 && !p.eof() && p.peek() == delim[0]; k++ {
				b.WriteByte(delim[0])
				p.i++
			}
			return b.String(), nil
		}
		c := p.peek()
		p.i++
		switch {
		case c == '\n':
			p.line++
			b.WriteByte(c)
		case c == '\\' && escapes:
			// Barra al final de línea: se come el espacio siguiente.
			j := p.i
			for j < len(p.s) && (p.s[j] == ' ' || p.s[j] == '\t') {
				j++
			}
			if j < len(p.s) && p.s[j] == '\n' {
				p.i = j
				for !p.eof() && (p.peek() == ' ' || p.peek() == '\t' || p.peek() == '\n') {
					if p.peek() == '\n' {
						p.line++
					}
					p.i++
				}
				continue
			}
			if err := p.escape(&b); err != nil {
				return "", err
			}
		default:
			b.WriteByte(c)
		}
	}
}

func (p *tomlParser) array() ([]any, error) {
	out := []any{}
	for {
		p.skipBlank()
		if p.peek() == ']' {
			p.i++
			return out, nil
		}
		v, err := p.value()
		if err != nil {
			return nil, err
		}
		out = append(out, v)
		p.skipBlank()
		switch p.peek() {
		case ',':
			p.i++
		case ']':
			p.i++
			return out, nil
		default:
			return nil, p.errf("arreglo mal formado")
		}
	}
}

func (p *tomlParser) inlineTable() (table, error) {
	t := table{}
	p.skipSpace()
	if p.peek() == '}' {
		p.i++
		return t, nil
	}
	for {
		p.skipSpace()
		if err := p.keyValue(t); err != nil {
			return nil, err
		}
		p.skipSpace()
		switch p.peek() {
		case ',':
			p.i++
		case '}':
			p.i++
			return t, nil
		default:
			return nil, p.errf("tabla en línea mal formada")
		}
	}
}
