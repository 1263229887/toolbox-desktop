package main

// ---- 与 JS 语义对齐的小工具：移植自 Node 的逻辑大量依赖 || / ?. 这类真值判断 ----

// truthy 按 JS 的 || 语义判断真值：nil、false、0、NaN、"" 为假。
func truthy(v any) bool {
	switch x := v.(type) {
	case nil:
		return false
	case bool:
		return x
	case string:
		return x != ""
	case float64:
		return x != 0 && x == x
	case int:
		return x != 0
	case int64:
		return x != 0
	}
	return true
}

// orVal 等价于 JS 的 `a || b`。
func orVal(a, b any) any {
	if truthy(a) {
		return a
	}
	return b
}

func asString(v any) string {
	s, _ := v.(string)
	return s
}

func asMap(v any) map[string]any {
	m, _ := v.(map[string]any)
	return m
}

func asSlice(v any) []any {
	s, _ := v.([]any)
	return s
}

// at 沿路径取值，等价于一串 ?. 链：元素为 string 时按下标取 map 键，为 int 时取数组元素。
// 路径中途类型不符或越界返回 nil。
func at(v any, path ...any) any {
	for _, p := range path {
		switch key := p.(type) {
		case string:
			v = asMap(v)[key]
		case int:
			s := asSlice(v)
			if key < 0 || key >= len(s) {
				return nil
			}
			v = s[key]
		}
		if v == nil {
			return nil
		}
	}
	return v
}

// strAt 取字符串字段，缺失或类型不符返回空串。
func strAt(v any, path ...any) string {
	return asString(at(v, path...))
}

// cutRunes 按 JS 的 String.prototype.slice 语义截断（按字符而非字节）。
func cutRunes(s string, n int) string {
	if n <= 0 {
		return ""
	}
	rs := []rune(s)
	if len(rs) <= n {
		return s
	}
	return string(rs[:n])
}
