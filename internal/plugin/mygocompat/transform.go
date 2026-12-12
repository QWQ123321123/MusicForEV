// Package mygocompat provides a deliberately small, dependency-free bridge for
// single-file MyGo Music plugins. It is not a general ESM or Node.js runtime.
package mygocompat

import (
	"errors"
	"fmt"
	"strings"
	"unicode"
	"unicode/utf8"
)

// TransformResult contains a CommonJS program and the MyGo hooks exported by it.
type TransformResult struct {
	Source  string
	Exports []string
	Imports []string
}

type exportBinding struct {
	local    string
	exported string
}

// Transform converts supported ESM import/export forms (and pure CommonJS modules) to CommonJS
// compatible with goja and MusicForEV's contained plugin-local require().
func Transform(filename, source string) (TransformResult, error) {
	return transformJS(filename, source, false)
}

// TransformSubmodule transforms an imported helper module (which may export arbitrary helper names or have no exports).
func TransformSubmodule(filename, source string) (TransformResult, error) {
	return transformJS(filename, source, true)
}

func transformJS(filename, source string, allowEmptyExports bool) (TransformResult, error) {
	if strings.TrimSpace(source) == "" {
		return TransformResult{}, errors.New("插件入口为空")
	}
	s := scanner{src: source, topObjects: map[string][]string{}}
	var bindings []exportBinding
	var reExports []string
	var imports []string
	var defaultExports []string
	defaultExport := false
	hasCJS := false
	importSeq := 0
	for s.pos < len(s.src) {
		if err := s.skipIgnored(); err != nil {
			return TransformResult{}, err
		}
		if s.pos >= len(s.src) {
			break
		}
		if isIdentStartAt(s.src, s.pos) {
			start := s.pos
			word := readIdent(s.src, &s.pos)
			if word == "module" && s.prevSignificant != '.' && strings.HasPrefix(s.src[s.pos:], ".exports") {
				hasCJS = true
			}
			if word == "exports" && s.prevSignificant != '.' && s.pos < len(s.src) && s.src[s.pos] == '.' {
				hasCJS = true
			}
			if s.depth == 0 && word == "await" {
				return TransformResult{}, errors.New("不支持的顶层 await")
			}
			if s.depth == 0 && word == "import" && s.prevSignificant != '.' {
				spec, err := s.parseImport(start, &importSeq)
				if err != nil {
					return TransformResult{}, fmt.Errorf("%s: %w", filename, err)
				}
				imports = append(imports, spec)
				continue
			}
			if word == "import" && s.prevSignificant != '.' {
				return TransformResult{}, errors.New("不支持动态 import() 模块加载")
			}
			if s.depth == 0 && (word == "const" || word == "let" || word == "var") {
				s.captureTopObjectDecl()
				s.prevSignificant = rune(word[len(word)-1])
				continue
			}
			if s.depth != 0 || word != "export" {
				if keywordAllowsRegex(word) {
					s.prevSignificant = '='
				} else {
					s.prevSignificant = rune(word[len(word)-1])
				}
				continue
			}
			if defaultExport {
				return TransformResult{}, errors.New("不支持混用多个 default/named export 形式")
			}
			if err := s.parseExport(start, &bindings, &reExports, &imports, &importSeq, &defaultExport, &defaultExports); err != nil {
				return TransformResult{}, fmt.Errorf("%s: %w", filename, err)
			}
			continue
		}
		r, size := utf8.DecodeRuneInString(s.src[s.pos:])
		s.pos += size
		switch r {
		case '{', '(', '[':
			s.depth++
		case '}', ')', ']':
			if s.depth > 0 {
				s.depth--
			}
		}
		s.prevSignificant = r
	}
	hasESMExports := len(bindings) > 0 || defaultExport || len(reExports) > 0
	if hasCJS && hasESMExports {
		return TransformResult{}, errors.New("MyGo Music 兼容模式不接受 CommonJS 与 ESM export 混写")
	}
	if !hasESMExports {
		if hasCJS {
			cjsNames := scanCJSExports(source)
			if len(cjsNames) == 0 && !allowEmptyExports {
				return TransformResult{}, errors.New("CommonJS 插件未导出任何可识别的钩子")
			}
			return TransformResult{Source: s.src, Exports: cjsNames, Imports: imports}, nil
		}
		if allowEmptyExports {
			return TransformResult{Source: s.src, Imports: imports}, nil
		}
		return TransformResult{}, errors.New("未找到受支持的 MyGo Music ESM 或 CommonJS 导出")
	}
	var out strings.Builder
	out.Grow(len(s.src) + 48*len(bindings) + 64)
	out.WriteString(s.src)
	if !defaultExport {
		out.WriteString("\n;module.exports = Object.assign({__esModule: true}")
		for _, expr := range reExports {
			out.WriteString(", ")
			out.WriteString(expr)
		}
		if len(bindings) > 0 {
			out.WriteString(", {")
			seen := map[string]bool{}
			for _, b := range bindings {
				if seen[b.exported] {
					return TransformResult{}, fmt.Errorf("重复导出 %q", b.exported)
				}
				seen[b.exported] = true
				fmt.Fprintf(&out, "%s: %s,", b.exported, b.local)
			}
			out.WriteString("}")
		}
		out.WriteString(");\n")
	}
	var names []string
	if defaultExport {
		names = defaultExports
	} else {
		names = make([]string, len(bindings))
		for i, b := range bindings {
			names[i] = b.exported
		}
	}
	return TransformResult{Source: out.String(), Exports: names, Imports: imports}, nil
}

type scanner struct {
	src             string
	pos             int
	depth           int
	prevSignificant rune
	topObjects      map[string][]string
}

func (s *scanner) parseImport(start int, seq *int) (string, error) {
	if err := s.skipSpaceAndComments(); err != nil {
		return "", err
	}
	if s.pos >= len(s.src) {
		return "", errors.New("import 声明不完整")
	}
	// Side-effect import: import './foo.js';
	if s.src[s.pos] == '\'' || s.src[s.pos] == '"' {
		spec, err := s.readQuotedString()
		if err != nil {
			return "", err
		}
		if err := validateRelativeImportSpec(spec); err != nil {
			return "", err
		}
		s.consumeOptionalSemicolon()
		repl := fmt.Sprintf("require(%q);", spec)
		s.replaceRange(start, s.pos, repl)
		return spec, nil
	}

	var defaultIdent, nsIdent string
	var named []exportBinding

	if s.src[s.pos] == '*' {
		s.pos++
		if err := s.skipSpaceAndComments(); err != nil {
			return "", err
		}
		if readIdent(s.src, &s.pos) != "as" {
			return "", errors.New("import * 缺少 as 绑定")
		}
		if err := s.skipSpaceAndComments(); err != nil {
			return "", err
		}
		nsIdent = readIdent(s.src, &s.pos)
		if !validIdent(nsIdent) {
			return "", errors.New("import * as 缺少有效标识符")
		}
	} else if s.src[s.pos] == '{' {
		list, err := s.readNamedSpecifiers()
		if err != nil {
			return "", err
		}
		named = list
	} else if isIdentStartAt(s.src, s.pos) {
		defaultIdent = readIdent(s.src, &s.pos)
		if !validIdent(defaultIdent) {
			return "", errors.New("import 默认绑定标识符非法")
		}
		if err := s.skipSpaceAndComments(); err != nil {
			return "", err
		}
		if s.pos < len(s.src) && s.src[s.pos] == ',' {
			s.pos++
			if err := s.skipSpaceAndComments(); err != nil {
				return "", err
			}
			if s.pos < len(s.src) && s.src[s.pos] == '{' {
				list, err := s.readNamedSpecifiers()
				if err != nil {
					return "", err
				}
				named = list
			} else if s.pos < len(s.src) && s.src[s.pos] == '*' {
				s.pos++
				if err := s.skipSpaceAndComments(); err != nil {
					return "", err
				}
				if readIdent(s.src, &s.pos) != "as" {
					return "", errors.New("import * 缺少 as 绑定")
				}
				if err := s.skipSpaceAndComments(); err != nil {
					return "", err
				}
				nsIdent = readIdent(s.src, &s.pos)
			}
		}
	} else {
		return "", errors.New("不支持的 import 语法")
	}

	if err := s.skipSpaceAndComments(); err != nil {
		return "", err
	}
	if readIdent(s.src, &s.pos) != "from" {
		return "", errors.New("import 缺少 from 子句")
	}
	if err := s.skipSpaceAndComments(); err != nil {
		return "", err
	}
	spec, err := s.readQuotedString()
	if err != nil {
		return "", err
	}
	if err := validateRelativeImportSpec(spec); err != nil {
		return "", err
	}
	s.consumeOptionalSemicolon()

	*seq++
	tmp := fmt.Sprintf("__mfev_imp%d", *seq)
	var b strings.Builder
	fmt.Fprintf(&b, "const %s=require(%q)", tmp, spec)
	if nsIdent != "" {
		fmt.Fprintf(&b, ",%s=%s", nsIdent, tmp)
	}
	if defaultIdent != "" {
		fmt.Fprintf(&b, ",%s=(%s&&%s.__esModule&&'default'in %s?%s.default:%s)", defaultIdent, tmp, tmp, tmp, tmp, tmp)
	}
	if len(named) > 0 {
		b.WriteString(",{")
		for idx, item := range named {
			if idx > 0 {
				b.WriteByte(',')
			}
			if item.local == item.exported {
				b.WriteString(item.local)
			} else {
				fmt.Fprintf(&b, "%s:%s", item.local, item.exported)
			}
		}
		fmt.Fprintf(&b, "}=%s", tmp)
	}
	b.WriteByte(';')
	s.replaceRange(start, s.pos, b.String())
	return spec, nil
}

func validateRelativeImportSpec(spec string) error {
	if !strings.HasPrefix(spec, "./") && !strings.HasPrefix(spec, "../") {
		return fmt.Errorf("仅支持插件目录内相对路径导入（./ 或 ../），不支持外部包 %q", spec)
	}
	return nil
}

func (s *scanner) readQuotedString() (string, error) {
	if s.pos >= len(s.src) || (s.src[s.pos] != '\'' && s.src[s.pos] != '"') {
		return "", errors.New("缺少字符串模块路径")
	}
	quote := s.src[s.pos]
	s.pos++
	start := s.pos
	for s.pos < len(s.src) {
		if s.src[s.pos] == '\\' {
			s.pos += 2
			continue
		}
		if s.src[s.pos] == quote {
			val := s.src[start:s.pos]
			s.pos++
			return val, nil
		}
		s.pos++
	}
	return "", errors.New("模块路径字符串未闭合")
}

func (s *scanner) readNamedSpecifiers() ([]exportBinding, error) {
	if s.pos >= len(s.src) || s.src[s.pos] != '{' {
		return nil, errors.New("缺少 {")
	}
	end := strings.IndexByte(s.src[s.pos+1:], '}')
	if end < 0 {
		return nil, errors.New("缺少 }")
	}
	end += s.pos + 1
	list := s.src[s.pos+1 : end]
	s.pos = end + 1
	var out []exportBinding
	for _, part := range strings.Split(list, ",") {
		fields := strings.Fields(part)
		switch len(fields) {
		case 0:
			continue
		case 1:
			if !validIdent(fields[0]) {
				return nil, fmt.Errorf("非法导入/导出标识符 %q", fields[0])
			}
			out = append(out, exportBinding{local: fields[0], exported: fields[0]})
		case 3:
			if fields[1] != "as" || !validIdent(fields[0]) || !validIdent(fields[2]) {
				return nil, fmt.Errorf("非法别名 %q", strings.TrimSpace(part))
			}
			out = append(out, exportBinding{local: fields[0], exported: fields[2]})
		default:
			return nil, fmt.Errorf("无法解析模块项 %q", strings.TrimSpace(part))
		}
	}
	return out, nil
}

func (s *scanner) consumeOptionalSemicolon() {
	s.skipSpace()
	if s.pos < len(s.src) && s.src[s.pos] == ';' {
		s.pos++
	}
}

func (s *scanner) replaceRange(start, end int, repl string) {
	s.src = s.src[:start] + repl + s.src[end:]
	s.pos = start + len(repl)
	s.prevSignificant = ';'
}

func scanCJSExports(source string) []string {
	var out []string
	seen := map[string]bool{}
	add := func(k string) {
		if validIdent(k) && !seen[k] {
			seen[k] = true
			out = append(out, k)
		}
	}
	if idx := strings.Index(source, "module.exports"); idx >= 0 {
		rest := source[idx+len("module.exports"):]
		if eq := strings.IndexByte(rest, '='); eq >= 0 {
			after := strings.TrimSpace(rest[eq+1:])
			if strings.HasPrefix(after, "{") {
				if keys, err := scanObjectKeys(after, 0); err == nil {
					for _, k := range keys {
						add(k)
					}
				}
			}
		}
	}
	// Also scan exports.<name> = ...
	pos := 0
	for {
		idx := strings.Index(source[pos:], "exports.")
		if idx < 0 {
			break
		}
		abs := pos + idx
		if abs > 0 && (isIdentPartAt(source, abs-1) || source[abs-1] == '.') {
			pos = abs + 8
			continue
		}
		p := abs + 8
		name := readIdent(source, &p)
		if validIdent(name) {
			for p < len(source) && (source[p] == ' ' || source[p] == '\t') {
				p++
			}
			if p < len(source) && source[p] == '=' && (p+1 >= len(source) || source[p+1] != '=') {
				add(name)
			}
		}
		pos = p
	}
	return out
}

func (s *scanner) parseExport(start int, bindings *[]exportBinding, reExports *[]string, imports *[]string, seq *int, defaultExport *bool, defaultExports *[]string) error {
	s.blank(start, s.pos)
	next := s.pos
	s.skipSpace()
	if s.pos >= len(s.src) {
		return errors.New("export 后缺少声明")
	}
	if s.src[s.pos] == '*' {
		s.pos++
		if err := s.skipSpaceAndComments(); err != nil {
			return err
		}
		if readIdent(s.src, &s.pos) != "from" {
			return errors.New("export * 缺少 from 子句")
		}
		if err := s.skipSpaceAndComments(); err != nil {
			return err
		}
		spec, err := s.readQuotedString()
		if err != nil {
			return err
		}
		if err := validateRelativeImportSpec(spec); err != nil {
			return err
		}
		s.consumeOptionalSemicolon()
		*seq++
		tmp := fmt.Sprintf("__mfev_re%d", *seq)
		*imports = append(*imports, spec)
		*reExports = append(*reExports, tmp)
		s.replaceRange(start, s.pos, fmt.Sprintf("const %s=require(%q);", tmp, spec))
		return nil
	}
	if strings.HasPrefix(s.src[s.pos:], "default") && identBoundary(s.src, s.pos+7) {
		defEnd := s.pos + 7
		s.pos = defEnd
		if err := s.skipSpaceAndComments(); err != nil {
			return err
		}
		if s.pos >= len(s.src) {
			return errors.New("export default 后缺少对象表达式")
		}
		// Support `export default [async] function name(...)` and `export default class name`
		// alongside named exports in helper submodules.
		probe := s.pos
		if strings.HasPrefix(s.src[probe:], "async") && identBoundary(s.src, probe+5) {
			probe += 5
			for probe < len(s.src) && (s.src[probe] == ' ' || s.src[probe] == '\t') {
				probe++
			}
		}
		if (strings.HasPrefix(s.src[probe:], "function") && identBoundary(s.src, probe+8)) ||
			(strings.HasPrefix(s.src[probe:], "class") && identBoundary(s.src, probe+5)) {
			kwLen := 8
			if strings.HasPrefix(s.src[probe:], "class") {
				kwLen = 5
			}
			np := probe + kwLen
			for np < len(s.src) && (s.src[np] == ' ' || s.src[np] == '\t') {
				np++
			}
			declName := readIdent(s.src, &np)
			if validIdent(declName) {
				s.blank(start, s.pos)
				*bindings = append(*bindings, exportBinding{local: declName, exported: "default"})
				return nil
			}
		}
		if len(*bindings) > 0 {
			return errors.New("不支持混用 default 与 named export")
		}
		exprStart := s.pos
		var extracted []string
		switch {
		case s.src[exprStart] == '{':
			keys, err := scanObjectKeys(s.src, exprStart)
			if err != nil {
				return err
			}
			extracted = keys
		case isIdentStartAt(s.src, exprStart):
			p := exprStart
			ident := readIdent(s.src, &p)
			if keys, ok := s.topObjects[ident]; ok {
				extracted = keys
			} else {
				extracted = []string{"default"}
			}
		default:
			extracted = []string{"default"}
		}
		const prefix = "module.exports="
		s.src = s.src[:start] + prefix + s.src[exprStart:]
		s.pos = start + len(prefix)
		s.prevSignificant = '='
		*defaultExport = true
		*defaultExports = extracted
		return nil
	}
	if strings.HasPrefix(s.src[s.pos:], "async") && identBoundary(s.src, s.pos+5) {
		s.pos += 5
		s.skipSpace()
	}
	if strings.HasPrefix(s.src[s.pos:], "function") && identBoundary(s.src, s.pos+8) {
		s.pos += 8
		s.skipSpace()
		name := readIdent(s.src, &s.pos)
		if !validIdent(name) {
			return errors.New("导出函数缺少名称")
		}
		*bindings = append(*bindings, exportBinding{local: name, exported: name})
		return nil
	}
	if strings.HasPrefix(s.src[s.pos:], "class") && identBoundary(s.src, s.pos+5) {
		s.pos += 5
		s.skipSpace()
		name := readIdent(s.src, &s.pos)
		if !validIdent(name) {
			return errors.New("导出类缺少名称")
		}
		*bindings = append(*bindings, exportBinding{local: name, exported: name})
		return nil
	}
	for _, kw := range []string{"const", "let", "var"} {
		if strings.HasPrefix(s.src[s.pos:], kw) && identBoundary(s.src, s.pos+len(kw)) {
			s.pos += len(kw)
			s.skipSpace()
			name := readIdent(s.src, &s.pos)
			if !validIdent(name) {
				return errors.New("导出变量缺少名称；暂不支持解构导出")
			}
			*bindings = append(*bindings, exportBinding{local: name, exported: name})
			return nil
		}
	}
	if s.src[s.pos] == '{' {
		list, err := s.readNamedSpecifiers()
		if err != nil {
			return err
		}
		s.skipSpace()
		if strings.HasPrefix(s.src[s.pos:], "from") && identBoundary(s.src, s.pos+4) {
			s.pos += 4
			if err := s.skipSpaceAndComments(); err != nil {
				return err
			}
			spec, err := s.readQuotedString()
			if err != nil {
				return err
			}
			if err := validateRelativeImportSpec(spec); err != nil {
				return err
			}
			s.consumeOptionalSemicolon()
			*seq++
			tmp := fmt.Sprintf("__mfev_re%d", *seq)
			*imports = append(*imports, spec)
			for _, item := range list {
				*bindings = append(*bindings, exportBinding{local: tmp + "." + item.local, exported: item.exported})
			}
			s.replaceRange(start, s.pos, fmt.Sprintf("const %s=require(%q);", tmp, spec))
			return nil
		}
		*bindings = append(*bindings, list...)
		if s.pos < len(s.src) && s.src[s.pos] == ';' {
			s.pos++
		}
		s.blank(next, s.pos)
		return nil
	}
	return errors.New("不支持的 export 形式")
}

func (s *scanner) skipIgnored() error {
	for s.pos < len(s.src) {
		r, size := utf8.DecodeRuneInString(s.src[s.pos:])
		if unicode.IsSpace(r) {
			s.pos += size
			continue
		}
		switch {
		case r == '\'' || r == '"':
			if err := s.skipString(byte(r)); err != nil {
				return err
			}
		case r == '`':
			if err := s.skipTemplate(); err != nil {
				return err
			}
		case r == '/' && s.pos+1 < len(s.src) && s.src[s.pos+1] == '/':
			s.pos += 2
			for s.pos < len(s.src) && s.src[s.pos] != '\n' {
				s.pos++
			}
		case r == '/' && s.pos+1 < len(s.src) && s.src[s.pos+1] == '*':
			end := strings.Index(s.src[s.pos+2:], "*/")
			if end < 0 {
				return errors.New("未闭合的块注释")
			}
			s.pos += end + 4
		case r == '/' && regexCanFollow(s.prevSignificant):
			if err := s.skipRegex(); err != nil {
				return err
			}
		default:
			return nil
		}
	}
	return nil
}

func (s *scanner) skipString(quote byte) error {
	s.pos++
	for s.pos < len(s.src) {
		if s.src[s.pos] == '\\' {
			s.pos += 2
			continue
		}
		if s.src[s.pos] == quote {
			s.pos++
			return nil
		}
		s.pos++
	}
	return errors.New("未闭合的字符串或模板字面量")
}

func (s *scanner) skipTemplate() error {
	s.pos++ // opening backtick
	for s.pos < len(s.src) {
		ch := s.src[s.pos]
		if ch == '\\' {
			s.pos += 2
			continue
		}
		if ch == '`' {
			s.pos++
			return nil
		}
		if ch == '$' && s.pos+1 < len(s.src) && s.src[s.pos+1] == '{' {
			s.pos += 2
			braceDepth := 1
			for s.pos < len(s.src) && braceDepth > 0 {
				if err := s.skipIgnored(); err != nil {
					return err
				}
				if s.pos >= len(s.src) {
					break
				}
				c := s.src[s.pos]
				s.pos++
				switch c {
				case '{':
					braceDepth++
					s.prevSignificant = '{'
				case '}':
					braceDepth--
					s.prevSignificant = '}'
				default:
					s.prevSignificant = rune(c)
				}
			}
			if braceDepth != 0 {
				return errors.New("未闭合的模板字符串插值表达式")
			}
			continue
		}
		s.pos++
	}
	return errors.New("未闭合的字符串或模板字面量")
}

func (s *scanner) skipRegex() error {
	s.pos++
	inClass := false
	for s.pos < len(s.src) {
		c := s.src[s.pos]
		if c == '\\' {
			s.pos += 2
			continue
		}
		if c == '[' {
			inClass = true
		} else if c == ']' {
			inClass = false
		} else if c == '/' && !inClass {
			s.pos++
			for s.pos < len(s.src) && isIdentStartAt(s.src, s.pos) {
				s.pos++
			}
			return nil
		} else if c == '\n' || c == '\r' {
			return errors.New("未闭合的正则字面量")
		}
		s.pos++
	}
	return errors.New("未闭合的正则字面量")
}

func (s *scanner) skipSpace() {
	for s.pos < len(s.src) {
		r, size := utf8.DecodeRuneInString(s.src[s.pos:])
		if !unicode.IsSpace(r) {
			return
		}
		s.pos += size
	}
}

func (s *scanner) blank(start, end int) {
	if end <= start {
		return
	}
	s.src = s.src[:start] + strings.Repeat(" ", end-start) + s.src[end:]
}

func readIdent(src string, pos *int) string {
	start := *pos
	for *pos < len(src) && isIdentPartAt(src, *pos) {
		_, size := utf8.DecodeRuneInString(src[*pos:])
		*pos += size
	}
	return src[start:*pos]
}

func validIdent(s string) bool {
	if s == "" || !isIdentStartAt(s, 0) {
		return false
	}
	for i := 0; i < len(s); {
		if !isIdentPartAt(s, i) {
			return false
		}
		_, size := utf8.DecodeRuneInString(s[i:])
		i += size
	}
	return true
}

func isIdentStartAt(s string, i int) bool {
	if i >= len(s) {
		return false
	}
	r, _ := utf8.DecodeRuneInString(s[i:])
	return r == '_' || r == '$' || unicode.IsLetter(r)
}

func isIdentPartAt(s string, i int) bool {
	if i >= len(s) {
		return false
	}
	r, _ := utf8.DecodeRuneInString(s[i:])
	return r == '_' || r == '$' || unicode.IsLetter(r) || unicode.IsDigit(r)
}

func identBoundary(s string, i int) bool { return i >= len(s) || !isIdentPartAt(s, i) }

func regexCanFollow(prev rune) bool {
	if prev == 0 {
		return true
	}
	return strings.ContainsRune("=([{!,:;?&|+-*%^~<>", prev)
}

func keywordAllowsRegex(word string) bool {
	switch word {
	case "return", "case", "throw", "else", "do", "typeof", "delete", "void", "in", "of", "new", "yield", "await":
		return true
	default:
		return false
	}
}

func (s *scanner) skipSpaceAndComments() error {
	for s.pos < len(s.src) {
		r, size := utf8.DecodeRuneInString(s.src[s.pos:])
		if unicode.IsSpace(r) {
			s.pos += size
			continue
		}
		if r == '/' && s.pos+1 < len(s.src) && s.src[s.pos+1] == '/' {
			s.pos += 2
			for s.pos < len(s.src) && s.src[s.pos] != '\n' {
				s.pos++
			}
			continue
		}
		if r == '/' && s.pos+1 < len(s.src) && s.src[s.pos+1] == '*' {
			end := strings.Index(s.src[s.pos+2:], "*/")
			if end < 0 {
				return errors.New("未闭合的块注释")
			}
			s.pos += end + 4
			continue
		}
		return nil
	}
	return nil
}

// captureTopObjectDecl peeks ahead after a top-level const/let/var keyword to record
// simple `<name> = { ... }` object literals so `export default <name>` can extract its keys.
// It never mutates s.pos or s.src.
func (s *scanner) captureTopObjectDecl() {
	probe := scanner{src: s.src, pos: s.pos}
	if err := probe.skipIgnored(); err != nil {
		return
	}
	if probe.pos >= len(probe.src) || !isIdentStartAt(probe.src, probe.pos) {
		return
	}
	name := readIdent(probe.src, &probe.pos)
	if !validIdent(name) {
		return
	}
	if err := probe.skipIgnored(); err != nil {
		return
	}
	if probe.pos >= len(probe.src) || probe.src[probe.pos] != '=' {
		return
	}
	if probe.pos+1 < len(probe.src) && probe.src[probe.pos+1] == '=' {
		return
	}
	probe.pos++
	if err := probe.skipIgnored(); err != nil {
		return
	}
	if probe.pos >= len(probe.src) || probe.src[probe.pos] != '{' {
		return
	}
	if keys, err := scanObjectKeys(probe.src, probe.pos); err == nil && len(keys) > 0 {
		s.topObjects[name] = keys
	}
}

// scanObjectKeys extracts top-level property/method names from a JavaScript object literal starting at openBrace.
func scanObjectKeys(src string, openBrace int) ([]string, error) {
	if openBrace < 0 || openBrace >= len(src) || src[openBrace] != '{' {
		return nil, errors.New("对象字面量缺少起始 {")
	}
	sub := scanner{src: src, pos: openBrace + 1, prevSignificant: '{'}
	seen := map[string]bool{}
	var keys []string
	expectKey := true
	depth := 0

	addKey := func(name string) {
		if name == "" || seen[name] {
			return
		}
		seen[name] = true
		keys = append(keys, name)
	}

	for sub.pos < len(sub.src) {
		if depth == 0 && expectKey {
			if err := sub.skipSpaceAndComments(); err != nil {
				return nil, err
			}
		} else {
			if err := sub.skipIgnored(); err != nil {
				return nil, err
			}
		}
		if sub.pos >= len(sub.src) {
			return nil, errors.New("default export 对象字面量未闭合")
		}
		ch := sub.src[sub.pos]
		if depth == 0 && ch == '}' {
			return keys, nil
		}
		if depth == 0 && expectKey {
			if ch == ',' {
				sub.pos++
				sub.prevSignificant = ','
				continue
			}
			// Quoted string property key: "search": fn or 'stream'() {}
			if ch == '"' || ch == '\'' {
				keyStart := sub.pos + 1
				if err := sub.skipString(ch); err != nil {
					return nil, err
				}
				rawKey := strings.TrimSpace(sub.src[keyStart : sub.pos-1])
				if validIdent(rawKey) {
					addKey(rawKey)
				}
				expectKey = false
				sub.prevSignificant = '"'
				continue
			}
			// Identifier key, method, async method, or getter/setter.
			if isIdentStartAt(sub.src, sub.pos) {
				word := readIdent(sub.src, &sub.pos)
				if word == "async" || word == "get" || word == "set" {
					savePos := sub.pos
					if err := sub.skipSpaceAndComments(); err != nil {
						return nil, err
					}
					if sub.pos < len(sub.src) {
						nextCh := sub.src[sub.pos]
						if nextCh == '*' {
							sub.pos++
							_ = sub.skipSpaceAndComments()
						}
						if sub.pos < len(sub.src) && isIdentStartAt(sub.src, sub.pos) {
							methodName := readIdent(sub.src, &sub.pos)
							addKey(methodName)
							expectKey = false
							sub.prevSignificant = 'a'
							continue
						}
						if sub.pos < len(sub.src) && (sub.src[sub.pos] == '"' || sub.src[sub.pos] == '\'') {
							q := sub.src[sub.pos]
							ks := sub.pos + 1
							if err := sub.skipString(q); err != nil {
								return nil, err
							}
							if rawKey := strings.TrimSpace(sub.src[ks : sub.pos-1]); validIdent(rawKey) {
								addKey(rawKey)
							}
							expectKey = false
							sub.prevSignificant = '"'
							continue
						}
					}
					sub.pos = savePos
				}
				addKey(word)
				expectKey = false
				sub.prevSignificant = rune(word[len(word)-1])
				continue
			}
			// Generator method `*foo()` or spread `...other` or computed `[expr]`.
			if ch == '*' {
				sub.pos++
				if err := sub.skipSpaceAndComments(); err != nil {
					return nil, err
				}
				if sub.pos < len(sub.src) && isIdentStartAt(sub.src, sub.pos) {
					addKey(readIdent(sub.src, &sub.pos))
				}
				expectKey = false
				sub.prevSignificant = '*'
				continue
			}
			expectKey = false
		}

		// Consume value expression tokens until top-level ',' or '}'.
		if isIdentStartAt(sub.src, sub.pos) {
			word := readIdent(sub.src, &sub.pos)
			if keywordAllowsRegex(word) {
				sub.prevSignificant = '='
			} else {
				sub.prevSignificant = rune(word[len(word)-1])
			}
			continue
		}
		r, size := utf8.DecodeRuneInString(sub.src[sub.pos:])
		sub.pos += size
		switch r {
		case '{', '(', '[':
			depth++
		case '}', ')', ']':
			if depth > 0 {
				depth--
			}
		case ',':
			if depth == 0 {
				expectKey = true
			}
		}
		sub.prevSignificant = r
	}
	return nil, errors.New("default export 对象字面量未闭合")
}
