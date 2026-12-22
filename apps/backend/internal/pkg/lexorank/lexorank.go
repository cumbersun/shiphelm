// Package lexorank 提供 LexoRank 风格的字符串排序键（§5.1）：
// 插入取邻居中位；字母表 a-z（a=0 … z=25）；生成的键永不以 'a' 结尾，
// 因此任意两个生成键之间总能再插入；键长退化由清理任务局部重编号兜底。
package lexorank

// Default 新集合/新分组的初始键。
const Default = "n"

// Between 返回严格介于 a、b 之间的键；a=""（负无穷）、b=""（正无穷）。
// 调用方保证 a < b（b 非空时）；传入非法键先经 Normalize。
func Between(a, b string) string {
	out := make([]byte, 0, len(a)+2)
	i := 0
	for {
		ca := 0
		if i < len(a) {
			ca = int(a[i] - 'a')
		}
		cb := 26
		if b != "" {
			cb = 0
			if i < len(b) {
				cb = int(b[i] - 'a')
			}
		}
		if ca == cb {
			out = append(out, byte('a'+ca))
			i++
			continue
		}
		mid := (ca + cb) / 2
		if mid > ca {
			out = append(out, byte('a'+mid))
			return string(out)
		}
		// 相邻位（mid==ca）：收下 ca 后，上界退化为正无穷继续找空隙。
		out = append(out, byte('a'+ca))
		i++
		b = ""
	}
}

// Valid 键非空、仅含 a-z 且不以 'a' 结尾（生成键的不变式）。
func Valid(key string) bool {
	if key == "" || key[len(key)-1] == 'a' {
		return false
	}
	for i := 0; i < len(key); i++ {
		if key[i] < 'a' || key[i] > 'z' {
			return false
		}
	}
	return true
}

// Normalize 非法键回退为缺省中位键。
func Normalize(key string) string {
	if Valid(key) {
		return key
	}
	return Default
}
